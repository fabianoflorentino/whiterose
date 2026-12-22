package update

import (
	"context"
	"fmt"
	"go/version"
	"io"
	"os"
	"path/filepath"
	"strconv"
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
	StatusBlocked    = "blocked"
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
	if cfg == nil {
		return newChange(project, "go version", current, ""), nil
	}

	guard, guardEnabled := guardStrategy(project)
	if major {
		guard = entities.StrategyMajor
		guardEnabled = true
	}

	if cached, ok := s.releases.(*CachedReleaseSource); ok {
		cached.SetTTL(cfg.CacheTTLDuration())
	}

	desired := strings.ToLower(strings.TrimSpace(cfg.DesiredTarget()))
	resolutionNeeded := desired == "latest-stable" || desired == "stable" ||
		desired == "latest-patch" || desired == "latest" || desired == "next-minor"
	verify := cfg.VerifyMode() != entities.VerifyNone
	guardNeedsReleases := guardEnabled && guard == entities.StrategyMinor

	var releases []string
	if resolutionNeeded || verify || guardNeedsReleases {
		fetched, err := s.loadReleases()
		if err != nil {
			if resolutionNeeded || verify {
				target := normalizeGoVersion(desired)
				if resolutionNeeded {
					target = ""
				}
				return newChangeWithStatus(project, "go version", current, target, StatusUnverified), nil
			}
			releases = nil
		} else {
			releases = fetched
		}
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

	if guardEnabled && guardBlocks(current, target, guard, releases) {
		change.Status = StatusBlocked
		return change, nil
	}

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

// guardStrategy returns the update strategy that locks how far the Go version
// may move. The lock is read from goMod.updateStrategy; when it is absent there
// is no lock and any target is allowed.
func guardStrategy(project entities.UpdateProject) (entities.UpdateStrategy, bool) {
	if project.GoMod != nil && project.GoMod.UpdateStrategy != "" {
		return entities.ParseUpdateStrategy(project.GoMod.UpdateStrategy.String()), true
	}
	return entities.StrategyPatch, false
}

// guardBlocks reports whether the target is beyond what the strategy permits.
//
//	patch: same minor line only (1.27.x).
//	minor: same minor line, or a newer minor only if it has a stable release.
//	major: any version.
func guardBlocks(current, target string, strategy entities.UpdateStrategy, releases []string) bool {
	if current == "" || target == "" {
		return false
	}
	if version.Compare(withGoPrefix(target), withGoPrefix(current)) <= 0 {
		return false
	}

	cmaj, cmin, cok := parseMajorMinor(current)
	tmaj, tmin, tok := parseMajorMinor(target)
	if !cok || !tok {
		return false
	}

	switch strategy {
	case entities.StrategyMajor:
		return false
	case entities.StrategyMinor:
		if tmaj != cmaj {
			return true
		}
		if tmin > cmin {
			return !hasMinorStable(releases, tmaj, tmin)
		}
		return false
	default:
		return tmaj != cmaj || tmin != cmin
	}
}

func parseMajorMinor(v string) (int, int, bool) {
	parts := strings.Split(normalizeGoVersion(v), ".")
	if len(parts) < 2 {
		return 0, 0, false
	}
	maj, err1 := strconv.Atoi(parts[0])
	min, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return maj, min, true
}

func hasMinorStable(releases []string, maj, min int) bool {
	prefix := fmt.Sprintf("%d.%d.", maj, min)
	for _, v := range releases {
		if strings.HasPrefix(normalizeGoVersion(v), prefix) {
			return true
		}
	}
	return false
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

	if project.DockerImage != nil && len(project.DockerImage.Images) > 0 {
		return planDockerImages(project, string(content))
	}

	current := s.extractDockerImage(string(content))
	if current == "" {
		return PlannedChange{}, fmt.Errorf("could not find base image in Dockerfile")
	}

	target := s.calculateNewDockerImage(current, strategy, major)
	if goTarget := concreteGoTarget(project); goTarget != "" {
		if derived := s.deriveImageTagResolved(current, "golang", goTarget); derived != "" {
			target = derived
		}
	}
	return newChange(project, "docker image", current, target), nil
}

// planDockerImages plans the alignment of the Dockerfile to the explicitly
// configured image list, matching by image name and tag suffix.
func planDockerImages(project entities.UpdateProject, content string) (PlannedChange, error) {
	var currents, targets []string
	for _, ref := range project.DockerImage.Images {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			continue
		}
		current := matchDockerImage(content, ref)
		if current == "" || current == ref {
			continue
		}
		currents = append(currents, current)
		targets = append(targets, ref)
	}

	if len(currents) == 0 {
		return newChange(project, "docker image", "", ""), nil
	}

	return newChange(project, "docker image", strings.Join(currents, ", "), strings.Join(targets, ", ")), nil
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
