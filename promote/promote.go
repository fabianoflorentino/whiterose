// Package promote inspects managed projects for open update pull requests,
// validates their CI checks, and merges eligible PRs into the base branch.
package promote

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/fabianoflorentino/whiterose/internal/domain/entities"
)

const (
	StatusReady     = "ready"
	StatusPending   = "pending"
	StatusFailed    = "failed"
	StatusNoChecks  = "no-checks"
	StatusNoPR      = "no-pr"
	StatusWrongBase = "wrong-base"
	StatusDirty     = "dirty"
	StatusOutOfSync = "out-of-sync"
	StatusOnBase    = "on-base"
	StatusError     = "error"
)

// ErrGHUnavailable is returned when the GitHub CLI is missing or not authenticated.
var ErrGHUnavailable = errors.New("GitHub CLI (gh) is required and must be authenticated locally; run `gh auth login`")

// Runner executes a command in an optional working directory.
type Runner interface {
	Run(dir, cmd string, args ...string) (string, error)
}

// RealRunner executes commands via os/exec.
type RealRunner struct{}

func (RealRunner) Run(dir, cmd string, args ...string) (string, error) {
	c := exec.Command(cmd, args...)
	if dir != "" {
		c.Dir = dir
	}
	out, err := c.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// Check is a single CI status check on a pull request.
type Check struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Bucket string `json:"bucket"`
	Link   string `json:"link,omitempty"`
}

// Result describes the promotion readiness of one project.
type Result struct {
	Name     string  `json:"name"`
	Path     string  `json:"path"`
	Branch   string  `json:"branch"`
	Base     string  `json:"base"`
	PR       int     `json:"pr,omitempty"`
	PRURL    string  `json:"pr_url,omitempty"`
	Checks   []Check `json:"checks,omitempty"`
	Status   string  `json:"status"`
	Reason   string  `json:"reason,omitempty"`
	Eligible bool    `json:"eligible"`
}

type prInfo struct {
	Number      int    `json:"number"`
	URL         string `json:"url"`
	State       string `json:"state"`
	HeadRefName string `json:"headRefName"`
	BaseRefName string `json:"baseRefName"`
	HeadRefOid  string `json:"headRefOid"`
}

// RequireGH verifies that gh is installed and authenticated.
func RequireGH(r Runner) error {
	if _, err := r.Run("", "gh", "--version"); err != nil {
		return fmt.Errorf("%w: %v", ErrGHUnavailable, err)
	}
	if _, err := r.Run("", "gh", "auth", "status"); err != nil {
		return ErrGHUnavailable
	}
	return nil
}

// Evaluate inspects every project and reports whether its open PR can be
// merged into base.
func Evaluate(r Runner, list []entities.Project, base string) []Result {
	if base == "" {
		base = "main"
	}
	results := make([]Result, 0, len(list))
	for _, project := range list {
		results = append(results, evaluateOne(r, project, base))
	}
	return results
}

func evaluateOne(r Runner, project entities.Project, base string) Result {
	res := Result{Name: project.Name, Path: project.Path, Base: base}
	if res.Name == "" {
		res.Name = project.Path
	}
	if res.Path == "" {
		res.Status = StatusError
		res.Reason = "path is empty"
		return res
	}

	branch, err := r.Run(res.Path, "git", "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		res.Status = StatusError
		res.Reason = "not a git repository"
		return res
	}
	res.Branch = branch

	if branch == base {
		res.Status = StatusOnBase
		res.Reason = "already on " + base
		return res
	}

	dirty, err := r.Run(res.Path, "git", "status", "--porcelain")
	if err != nil {
		res.Status = StatusError
		res.Reason = "failed to read git status"
		return res
	}
	if dirty != "" {
		res.Status = StatusDirty
		res.Reason = "uncommitted local changes"
		return res
	}

	headOID, err := r.Run(res.Path, "git", "rev-parse", "HEAD")
	if err != nil {
		res.Status = StatusError
		res.Reason = "failed to read HEAD"
		return res
	}

	prsJSON, err := r.Run(res.Path, "gh", "pr", "list",
		"--head", branch, "--state", "open",
		"--json", "number,url,state,headRefName,baseRefName,headRefOid", "--limit", "1")
	if err != nil {
		res.Status = StatusError
		res.Reason = "failed to query pull requests: " + err.Error()
		return res
	}

	var prs []prInfo
	if err := json.Unmarshal([]byte(prsJSON), &prs); err != nil {
		res.Status = StatusError
		res.Reason = "failed to parse pull requests: " + err.Error()
		return res
	}
	if len(prs) == 0 {
		res.Status = StatusNoPR
		res.Reason = "no open PR for branch " + branch
		return res
	}

	pr := prs[0]
	if pr.BaseRefName != base {
		res.Status = StatusWrongBase
		res.Reason = fmt.Sprintf("PR targets %q instead of %q", pr.BaseRefName, base)
		return res
	}
	if pr.HeadRefName != branch {
		res.Status = StatusNoPR
		res.Reason = "PR head does not match local branch"
		return res
	}
	if pr.HeadRefOid != "" && headOID != "" && pr.HeadRefOid != headOID {
		res.Status = StatusOutOfSync
		res.Reason = "local HEAD differs from PR head; push changes first"
		return res
	}

	res.PR = pr.Number
	res.PRURL = pr.URL

	out, _ := r.Run(res.Path, "gh", "pr", "checks", strconv.Itoa(pr.Number),
		"--json", "name,state,bucket,link")
	checks, parseErr := ParseChecks(out)
	if parseErr != nil || len(checks) == 0 {
		res.Status = StatusNoChecks
		res.Reason = "no CI checks reported"
		if parseErr != nil {
			res.Reason = "failed to parse CI checks: " + parseErr.Error()
		}
		return res
	}
	res.Checks = checks

	var failed, pending []string
	for _, check := range checks {
		switch strings.ToLower(check.Bucket) {
		case "pass", "skipping":
		case "fail", "cancel":
			failed = append(failed, check.Name)
		default:
			pending = append(pending, check.Name)
		}
	}

	if len(failed) > 0 {
		res.Status = StatusFailed
		res.Reason = "failed checks: " + strings.Join(failed, ", ")
		return res
	}
	if len(pending) > 0 {
		res.Status = StatusPending
		res.Reason = "pending checks: " + strings.Join(pending, ", ")
		return res
	}

	res.Status = StatusReady
	res.Eligible = true
	return res
}

// ParseChecks parses the JSON output of `gh pr checks --json`.
func ParseChecks(data string) ([]Check, error) {
	data = strings.TrimSpace(data)
	if data == "" {
		return nil, nil
	}
	var checks []Check
	if err := json.Unmarshal([]byte(data), &checks); err != nil {
		return nil, err
	}
	return checks, nil
}

// Merge merges the eligible PR using the given strategy (merge, squash, rebase).
func Merge(r Runner, res Result, method string) error {
	if !res.Eligible || res.PR == 0 {
		return fmt.Errorf("%s is not eligible for merge (%s)", res.Name, res.Status)
	}
	if method == "" {
		method = "merge"
	}
	if method != "merge" && method != "squash" && method != "rebase" {
		return fmt.Errorf("invalid merge method %q", method)
	}

	out, err := r.Run(res.Path, "gh", "pr", "merge", strconv.Itoa(res.PR), "--"+method)
	if err != nil {
		return fmt.Errorf("failed to merge PR #%d: %w\n%s", res.PR, err, out)
	}
	return nil
}

// PrintTable writes a human-readable promotion report.
func PrintTable(w io.Writer, results []Result) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "PROJECT\tBRANCH\tPR\tCI\tSTATUS\tDETAILS")
	for _, res := range results {
		pr := "-"
		if res.PR > 0 {
			pr = "#" + strconv.Itoa(res.PR)
		}
		ci := "-"
		if len(res.Checks) > 0 {
			pass := 0
			for _, c := range res.Checks {
				if strings.EqualFold(c.Bucket, "pass") || strings.EqualFold(c.Bucket, "skipping") {
					pass++
				}
			}
			ci = fmt.Sprintf("%d/%d", pass, len(res.Checks))
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
			res.Name, dash(res.Branch), pr, ci, res.Status, dash(res.Reason))
	}
	_ = tw.Flush()
}

// WriteJSON writes the results as indented JSON.
func WriteJSON(w io.Writer, results []Result) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(results)
}

func dash(value string) string {
	if value == "" {
		return "-"
	}
	return value
}
