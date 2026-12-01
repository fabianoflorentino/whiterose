package update

import (
	"context"
	"fmt"
	"go/version"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/fabianoflorentino/whiterose/internal/domain/entities"
)

const (
	StatusUpdate     = "update"
	StatusUpToDate   = "up-to-date"
	StatusDowngrade  = "downgrade"
	StatusUnreleased = "unreleased"
	StatusUnverified = "unverified"
	StatusClamped    = "clamped"
)

// PlannedChange describes a single update that would be applied to a project.
type PlannedChange struct {
	Project string
	Branch  string
	Kind    string
	Current string
	Target  string
	Status  string
}

// PlanGoMod returns the go.mod version change for a project without writing it.
// The candidate is validated against released Go versions.
func (s *UpdateService) PlanGoMod(project entities.UpdateProject, strategy entities.UpdateStrategy, major bool) (PlannedChange, error) {
	change, err := s.planGoDirective(project, "go.mod", strategy, major)
	if err != nil {
		return PlannedChange{}, err
	}

	releases, err := s.loadReleases()
	if err != nil {
		change.Status = StatusUnverified
		return change, nil
	}

	if !hasVersion(releases, change.Target) {
		change.Status = StatusUnreleased
	}

	if change.Status == StatusUpdate && isDowngrade(change.Current, change.Target) {
		change.Status = StatusDowngrade
	}

	return change, nil
}

// PlanGoVersion returns the Go version change for a project without writing it.
// The target may be a literal version or latest-stable/latest-patch/next-minor.
func (s *UpdateService) PlanGoVersion(project entities.UpdateProject, strategy entities.UpdateStrategy, major bool) (PlannedChange, error) {
	goModPath := filepath.Join(project.Path, "go.mod")
	if _, err := os.Stat(goModPath); err != nil {
		return PlannedChange{}, fmt.Errorf("go.mod not found in %s: %w", project.Path, err)
	}

	current := s.getCurrentGoVersion(goModPath)
	cfg := project.GoVersion

	if cfg != nil {
		if cached, ok := s.releases.(*CachedReleaseSource); ok {
			cached.SetTTL(cfg.CacheTTLDuration())
		}
	}

	desired := strings.ToLower(strings.TrimSpace(cfg.DesiredTarget()))
	resolutionNeeded := desired == "latest-stable" || desired == "stable" ||
		desired == "latest-patch" || desired == "latest" || desired == "next-minor"
	verify := cfg != nil && cfg.VerifyMode() != entities.VerifyNone

	var releases []string
	if resolutionNeeded || verify {
		fetched, err := s.loadReleases()
		if err != nil {
			target := normalizeGoVersion(desired)
			if resolutionNeeded {
				target = ""
			}
			return newChangeWithStatus(project, "go version", current, target, StatusUnverified), nil
		}
		releases = fetched
	}

	var target string
	switch desired {
	case "latest-stable", "stable":
		target = latestStable(releases)
	case "latest-patch", "latest":
		target = latestPatchOf(releases, current)
	case "next-minor":
		target = s.calculateNewVersion(current, entities.StrategyMinor, major)
	case "":
		target = s.calculateNewVersion(current, strategy, major)
	default:
		target = normalizeGoVersion(desired)
	}

	if target == "" {
		return newChangeWithStatus(project, "go version", current, "", StatusUnverified), nil
	}

	change := newChange(project, "go version", current, target)

	if verify && !hasVersion(releases, target) {
		switch cfg.NotFoundPolicy() {
		case entities.NotReleasedError:
			return PlannedChange{}, fmt.Errorf("go %s is not a released version", target)
		case entities.NotReleasedClamp:
			if latest := latestStable(releases); latest != "" {
				change = newChange(project, "go version", current, latest)
				change.Status = StatusClamped
			}
		default:
			change.Status = StatusUnreleased
		}
	}

	if change.Status == StatusUpdate && isDowngrade(change.Current, change.Target) {
		change.Status = StatusDowngrade
	}

	return change, nil
}

func (s *UpdateService) loadReleases() ([]string, error) {
	if s.releases == nil {
		return nil, fmt.Errorf("no Go release source configured")
	}

	return s.releases.Stable(context.Background())
}

func newChangeWithStatus(project entities.UpdateProject, kind, current, target, status string) PlannedChange {
	return PlannedChange{
		Project: project.Name,
		Kind:    kind,
		Current: current,
		Target:  target,
		Status:  status,
	}
}

func isDowngrade(current, target string) bool {
	if current == "" || target == "" {
		return false
	}

	return version.Compare(withGoPrefix(current), withGoPrefix(target)) > 0
}

func withGoPrefix(v string) string {
	if strings.HasPrefix(v, "go") {
		return v
	}
	return "go" + v
}

func (s *UpdateService) planGoDirective(project entities.UpdateProject, kind string, strategy entities.UpdateStrategy, major bool) (PlannedChange, error) {
	goModPath := filepath.Join(project.Path, "go.mod")
	if _, err := os.Stat(goModPath); err != nil {
		return PlannedChange{}, fmt.Errorf("go.mod not found in %s: %w", project.Path, err)
	}

	current := s.getCurrentGoVersion(goModPath)
	target := s.calculateNewVersion(current, strategy, major)
	return newChange(project, kind, current, target), nil
}

// PlanDockerImage returns the Docker base image change for a project without writing it.
func (s *UpdateService) PlanDockerImage(project entities.UpdateProject, strategy entities.UpdateStrategy, major bool) (PlannedChange, error) {
	dockerfilePath := filepath.Join(project.Path, "Dockerfile")

	content, err := os.ReadFile(dockerfilePath)
	if err != nil {
		return PlannedChange{}, fmt.Errorf("failed to read Dockerfile: %w", err)
	}

	current := s.extractDockerImage(string(content))
	if current == "" {
		return PlannedChange{}, fmt.Errorf("could not find base image in Dockerfile")
	}

	target := s.calculateNewDockerImage(current, strategy, major)
	return newChange(project, "docker image", current, target), nil
}

func newChange(project entities.UpdateProject, kind, current, target string) PlannedChange {
	status := StatusUpdate
	if target == "" || target == current {
		status = StatusUpToDate
	}

	return PlannedChange{
		Project: project.Name,
		Kind:    kind,
		Current: current,
		Target:  target,
		Status:  status,
	}
}

// PrintPlan writes the planned changes as a table.
func PrintPlan(w io.Writer, changes []PlannedChange) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "PROJECT\tBRANCH\tCHANGE\tCURRENT\tTARGET\tSTATUS")

	for _, change := range changes {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
			change.Project, planValue(change.Branch), change.Kind, planValue(change.Current), planValue(change.Target), change.Status)
	}

	_ = tw.Flush()
}

func planValue(value string) string {
	if value == "" {
		return "-"
	}
	return value
}
