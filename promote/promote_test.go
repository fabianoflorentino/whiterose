package promote

import (
	"errors"
	"strings"
	"testing"

	"github.com/fabianoflorentino/whiterose/internal/domain/entities"
)

type fakeResponse struct {
	out string
	err error
}

type fakeRunner struct {
	responses map[string]fakeResponse
	calls     []string
}

func (f *fakeRunner) Run(dir, cmd string, args ...string) (string, error) {
	key := cmd + " " + strings.Join(args, " ")
	f.calls = append(f.calls, key)
	if r, ok := f.responses[key]; ok {
		return r.out, r.err
	}
	return "", errors.New("unexpected command: " + key)
}

func baseResponses(branch, headOID, prs, checks string) map[string]fakeResponse {
	return map[string]fakeResponse{
		"git rev-parse --abbrev-ref HEAD": {out: branch},
		"git status --porcelain":          {out: ""},
		"git rev-parse HEAD":              {out: headOID},
		"gh pr list --head " + branch + " --state open --json number,url,state,headRefName,baseRefName,headRefOid --limit 1": {out: prs},
		"gh pr checks 42 --json name,state,bucket,link":                                                                      {out: checks},
	}
}

const openPR = `[{"number":42,"url":"https://github.com/org/repo/pull/42","state":"OPEN","headRefName":"update/test","baseRefName":"main","headRefOid":"abc123"}]`
const passChecks = `[{"name":"Test","state":"SUCCESS","bucket":"pass"},{"name":"Optional","state":"SKIPPED","bucket":"skipping"}]`

func TestEvaluate(t *testing.T) {
	tests := []struct {
		name      string
		responses map[string]fakeResponse
		want      string
		eligible  bool
	}{
		{
			name:      "ready when all checks pass",
			responses: baseResponses("update/test", "abc123", openPR, passChecks),
			want:      StatusReady,
			eligible:  true,
		},
		{
			name:      "ready ignoring skipped checks",
			responses: baseResponses("update/test", "abc123", openPR, `[{"name":"Test","state":"SUCCESS","bucket":"pass"},{"name":"Demo","state":"SKIPPED","bucket":"skipping"}]`),
			want:      StatusReady,
			eligible:  true,
		},
		{
			name:      "on base branch",
			responses: map[string]fakeResponse{"git rev-parse --abbrev-ref HEAD": {out: "main"}},
			want:      StatusOnBase,
		},
		{
			name: "dirty working tree",
			responses: map[string]fakeResponse{
				"git rev-parse --abbrev-ref HEAD": {out: "update/test"},
				"git status --porcelain":          {out: " M go.mod"},
			},
			want: StatusDirty,
		},
		{
			name:      "no open PR",
			responses: baseResponses("update/test", "abc123", `[]`, passChecks),
			want:      StatusNoPR,
		},
		{
			name:      "wrong base branch",
			responses: baseResponses("update/test", "abc123", `[{"number":42,"state":"OPEN","headRefName":"update/test","baseRefName":"development","headRefOid":"abc123"}]`, passChecks),
			want:      StatusWrongBase,
		},
		{
			name:      "local HEAD out of sync",
			responses: baseResponses("update/test", "def456", openPR, passChecks),
			want:      StatusOutOfSync,
		},
		{
			name:      "pending checks block merge",
			responses: baseResponses("update/test", "abc123", openPR, `[{"name":"Test","state":"PENDING","bucket":"pending"}]`),
			want:      StatusPending,
		},
		{
			name:      "failed checks block merge",
			responses: baseResponses("update/test", "abc123", openPR, `[{"name":"Lint","state":"FAILURE","bucket":"fail"}]`),
			want:      StatusFailed,
		},
		{
			name:      "no checks reported",
			responses: baseResponses("update/test", "abc123", openPR, `[]`),
			want:      StatusNoChecks,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &fakeRunner{responses: tt.responses}
			results := Evaluate(runner, []entities.Project{{Name: "repo", Path: "/tmp/repo"}}, "main")
			if len(results) != 1 {
				t.Fatalf("expected 1 result, got %d", len(results))
			}
			got := results[0]
			if got.Status != tt.want || got.Eligible != tt.eligible {
				t.Fatalf("got status=%q eligible=%v, want status=%q eligible=%v (reason=%q)",
					got.Status, got.Eligible, tt.want, tt.eligible, got.Reason)
			}
			if got.Eligible && got.PR != 42 {
				t.Fatalf("expected PR 42, got %d", got.PR)
			}
		})
	}
}

func TestRequireGH(t *testing.T) {
	ok := &fakeRunner{responses: map[string]fakeResponse{
		"gh --version":   {out: "gh version 2.108.0"},
		"gh auth status": {out: "Logged in"},
	}}
	if err := RequireGH(ok); err != nil {
		t.Fatalf("expected success, got %v", err)
	}

	missing := &fakeRunner{responses: map[string]fakeResponse{
		"gh --version": {err: errors.New("not found")},
	}}
	if err := RequireGH(missing); !errors.Is(err, ErrGHUnavailable) {
		t.Fatalf("expected ErrGHUnavailable, got %v", err)
	}

	unauth := &fakeRunner{responses: map[string]fakeResponse{
		"gh --version":   {out: "gh version 2.108.0"},
		"gh auth status": {err: errors.New("not logged in")},
	}}
	if err := RequireGH(unauth); !errors.Is(err, ErrGHUnavailable) {
		t.Fatalf("expected ErrGHUnavailable, got %v", err)
	}
}

func TestMerge(t *testing.T) {
	runner := &fakeRunner{responses: map[string]fakeResponse{
		"gh pr merge 42 --squash": {out: "Merged"},
	}}
	res := Result{Name: "repo", Path: "/tmp/repo", PR: 42, Status: StatusReady, Eligible: true}
	if err := Merge(runner, res, "squash"); err != nil {
		t.Fatalf("Merge failed: %v", err)
	}
	if len(runner.calls) != 1 || runner.calls[0] != "gh pr merge 42 --squash" {
		t.Fatalf("unexpected calls: %v", runner.calls)
	}

	if err := Merge(runner, Result{Name: "repo", Status: StatusPending}, "merge"); err == nil {
		t.Fatal("expected error for non-eligible result")
	}
	if err := Merge(runner, res, "invalid"); err == nil {
		t.Fatal("expected error for invalid method")
	}
}

func TestParseChecks(t *testing.T) {
	checks, err := ParseChecks(passChecks)
	if err != nil || len(checks) != 2 || checks[0].Name != "Test" {
		t.Fatalf("unexpected parse result: %v, %v", checks, err)
	}
	checks, err = ParseChecks("")
	if err != nil || len(checks) != 0 {
		t.Fatalf("expected empty checks, got %v, %v", checks, err)
	}
}
