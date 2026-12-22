package update

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fabianoflorentino/whiterose/internal/domain/entities"
)

type fakeReleaseSource struct {
	versions []string
	err      error
}

func (f *fakeReleaseSource) Stable(context.Context) ([]string, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.versions, nil
}

func serviceWithReleases(versions ...string) *UpdateService {
	service := New()
	service.SetReleaseSource(&fakeReleaseSource{versions: versions})
	return service
}

func writeGoMod(t *testing.T, version string) string {
	t.Helper()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module test\n\ngo "+version+"\n"), 0644); err != nil {
		t.Fatalf("failed to create go.mod: %v", err)
	}

	return dir
}

func TestPlanGoMod(t *testing.T) {
	tmpDir := writeGoMod(t, "1.24.0")

	change, err := serviceWithReleases("1.25.0").PlanGoMod(entities.UpdateProject{Name: "test", Path: tmpDir}, entities.StrategyMinor, false)
	if err != nil {
		t.Fatalf("PlanGoMod() error = %v", err)
	}

	if change.Current != "1.24.0" || change.Target != "1.25.0" {
		t.Errorf("unexpected change: %+v", change)
	}
	if change.Status != StatusUpdate {
		t.Errorf("Status = %q, want update", change.Status)
	}
}

func TestPlanGoModMissingFile(t *testing.T) {
	if _, err := New().PlanGoMod(entities.UpdateProject{Name: "test", Path: t.TempDir()}, entities.StrategyPatch, false); err == nil {
		t.Error("expected error for missing go.mod")
	}
}

func TestPlanGoModUnreleased(t *testing.T) {
	tmpDir := writeGoMod(t, "1.27.1")

	change, err := serviceWithReleases("1.27.4").PlanGoMod(entities.UpdateProject{Name: "test", Path: tmpDir}, entities.StrategyMinor, false)
	if err != nil {
		t.Fatalf("PlanGoMod() error = %v", err)
	}

	if change.Status != StatusUnreleased {
		t.Errorf("Status = %q, want unreleased", change.Status)
	}
	if change.Target != "1.28.0" {
		t.Errorf("Target = %q, want 1.28.0", change.Target)
	}
}

func TestPlanDockerImageUpToDate(t *testing.T) {
	tmpDir := t.TempDir()
	dockerfilePath := filepath.Join(tmpDir, "Dockerfile")

	if err := os.WriteFile(dockerfilePath, []byte("FROM alpine:latest\n"), 0644); err != nil {
		t.Fatalf("failed to create Dockerfile: %v", err)
	}

	change, err := New().PlanDockerImage(entities.UpdateProject{Name: "test", Path: tmpDir}, entities.StrategyMinor, false)
	if err != nil {
		t.Fatalf("PlanDockerImage() error = %v", err)
	}

	if change.Status != StatusUpToDate {
		t.Errorf("Status = %q, want up-to-date", change.Status)
	}
}

func TestPrintPlan(t *testing.T) {
	var buf bytes.Buffer
	PrintPlan(&buf, []PlannedChange{
		{Project: "alpha", Branch: "main", Kind: "go.mod", Current: "1.24.0", Target: "1.25.0", Status: StatusUpdate},
		{Project: "beta", Branch: "dev", Kind: "docker image", Current: "alpine:latest", Target: "alpine:latest", Status: StatusUpToDate},
	})

	output := buf.String()
	for _, want := range []string{"PROJECT", "BRANCH", "CHANGE", "alpha", "main", "go.mod", "1.25.0", "up-to-date"} {
		if !strings.Contains(output, want) {
			t.Errorf("output missing %q:\n%s", want, output)
		}
	}
}

func TestPlanGoVersionExplicit(t *testing.T) {
	project := entities.UpdateProject{
		Name:      "test",
		Path:      writeGoMod(t, "1.24.0"),
		GoVersion: &entities.GoVersionConfig{Version: "1.27.1"},
	}

	change, err := serviceWithReleases("1.27.4", "1.27.1").PlanGoVersion(project, entities.StrategyPatch, false)
	if err != nil {
		t.Fatalf("PlanGoVersion() error = %v", err)
	}

	if change.Target != "1.27.1" || change.Status != StatusUpdate {
		t.Errorf("unexpected change: %+v", change)
	}
}

func TestPlanGoVersionDowngrade(t *testing.T) {
	project := entities.UpdateProject{
		Name:      "test",
		Path:      writeGoMod(t, "1.27.4"),
		GoVersion: &entities.GoVersionConfig{Version: "1.27.1"},
	}

	change, err := serviceWithReleases("1.27.4", "1.27.1").PlanGoVersion(project, entities.StrategyPatch, false)
	if err != nil {
		t.Fatalf("PlanGoVersion() error = %v", err)
	}

	if change.Status != StatusDowngrade {
		t.Errorf("Status = %q, want downgrade", change.Status)
	}
	if change.Target != "1.27.1" {
		t.Errorf("Target = %q, want 1.27.1", change.Target)
	}
}

func TestPlanGoVersionUnreleased(t *testing.T) {
	project := entities.UpdateProject{
		Name:      "test",
		Path:      writeGoMod(t, "1.27.1"),
		GoVersion: &entities.GoVersionConfig{Target: "1.28.0"},
	}

	change, err := serviceWithReleases("1.27.4", "1.27.1").PlanGoVersion(project, entities.StrategyMinor, false)
	if err != nil {
		t.Fatalf("PlanGoVersion() error = %v", err)
	}

	if change.Status != StatusUnreleased {
		t.Errorf("Status = %q, want unreleased", change.Status)
	}
	if change.Target != "1.28.0" {
		t.Errorf("Target = %q, want 1.28.0", change.Target)
	}
}

func TestPlanGoVersionClamp(t *testing.T) {
	project := entities.UpdateProject{
		Name: "test",
		Path: writeGoMod(t, "1.27.1"),
		GoVersion: &entities.GoVersionConfig{
			Target:        "1.28.0",
			OnNotReleased: entities.NotReleasedClamp,
		},
	}

	change, err := serviceWithReleases("1.27.4", "1.26.11").PlanGoVersion(project, entities.StrategyMinor, false)
	if err != nil {
		t.Fatalf("PlanGoVersion() error = %v", err)
	}

	if change.Status != StatusClamped {
		t.Errorf("Status = %q, want clamped", change.Status)
	}
	if change.Target != "1.27.4" {
		t.Errorf("Target = %q, want 1.27.4", change.Target)
	}
}

func TestPlanGoVersionNotReleasedError(t *testing.T) {
	project := entities.UpdateProject{
		Name: "test",
		Path: writeGoMod(t, "1.27.1"),
		GoVersion: &entities.GoVersionConfig{
			Target:        "1.28.0",
			OnNotReleased: entities.NotReleasedError,
		},
	}

	if _, err := serviceWithReleases("1.27.4").PlanGoVersion(project, entities.StrategyMinor, false); err == nil {
		t.Error("expected error for unreleased Go version")
	}
}

func TestPlanGoVersionLatestStable(t *testing.T) {
	project := entities.UpdateProject{
		Name:      "test",
		Path:      writeGoMod(t, "1.27.1"),
		GoVersion: &entities.GoVersionConfig{Target: "latest-stable"},
	}

	change, err := serviceWithReleases("1.27.4", "1.26.11").PlanGoVersion(project, entities.StrategyPatch, false)
	if err != nil {
		t.Fatalf("PlanGoVersion() error = %v", err)
	}

	if change.Target != "1.27.4" {
		t.Errorf("Target = %q, want 1.27.4", change.Target)
	}
}

func TestPlanGoVersionLatestPatch(t *testing.T) {
	project := entities.UpdateProject{
		Name:      "test",
		Path:      writeGoMod(t, "1.27.1"),
		GoVersion: &entities.GoVersionConfig{Target: "latest-patch"},
	}

	change, err := serviceWithReleases("1.27.4", "1.27.3", "1.26.11").PlanGoVersion(project, entities.StrategyPatch, false)
	if err != nil {
		t.Fatalf("PlanGoVersion() error = %v", err)
	}

	if change.Target != "1.27.4" {
		t.Errorf("Target = %q, want 1.27.4", change.Target)
	}
}

func TestPlanGoVersionUnverified(t *testing.T) {
	service := New()
	service.SetReleaseSource(&fakeReleaseSource{err: errors.New("network down")})

	project := entities.UpdateProject{
		Name:      "test",
		Path:      writeGoMod(t, "1.27.1"),
		GoVersion: &entities.GoVersionConfig{Version: "1.27.4"},
	}

	change, err := service.PlanGoVersion(project, entities.StrategyPatch, false)
	if err != nil {
		t.Fatalf("PlanGoVersion() error = %v", err)
	}

	if change.Status != StatusUnverified {
		t.Errorf("Status = %q, want unverified", change.Status)
	}
}

func TestPlanGoVersionGuardBlocksPatch(t *testing.T) {
	project := entities.UpdateProject{
		Name:      "test",
		Path:      writeGoMod(t, "1.27.1"),
		GoMod:     &entities.GoModConfig{UpdateStrategy: entities.StrategyPatch},
		GoVersion: &entities.GoVersionConfig{Version: "1.28.0"},
	}

	change, err := serviceWithReleases("1.28.0").PlanGoVersion(project, entities.StrategyPatch, false)
	if err != nil {
		t.Fatalf("PlanGoVersion() error = %v", err)
	}

	if change.Status != StatusBlocked {
		t.Errorf("Status = %q, want blocked", change.Status)
	}
}

func TestPlanGoVersionGuardBlocksMinorNoStable(t *testing.T) {
	project := entities.UpdateProject{
		Name:      "test",
		Path:      writeGoMod(t, "1.27.1"),
		GoMod:     &entities.GoModConfig{UpdateStrategy: entities.StrategyMinor},
		GoVersion: &entities.GoVersionConfig{Version: "1.28.0"},
	}

	change, err := serviceWithReleases("1.27.4").PlanGoVersion(project, entities.StrategyMinor, false)
	if err != nil {
		t.Fatalf("PlanGoVersion() error = %v", err)
	}

	if change.Status != StatusBlocked {
		t.Errorf("Status = %q, want blocked", change.Status)
	}
}

func TestPlanGoVersionGuardMinorAllowsStable(t *testing.T) {
	project := entities.UpdateProject{
		Name:      "test",
		Path:      writeGoMod(t, "1.27.1"),
		GoMod:     &entities.GoModConfig{UpdateStrategy: entities.StrategyMinor},
		GoVersion: &entities.GoVersionConfig{Version: "1.28.0"},
	}

	change, err := serviceWithReleases("1.28.0", "1.27.4").PlanGoVersion(project, entities.StrategyMinor, false)
	if err != nil {
		t.Fatalf("PlanGoVersion() error = %v", err)
	}

	if change.Status != StatusUpdate || change.Target != "1.28.0" {
		t.Errorf("unexpected change: %+v", change)
	}
}

func TestPlanGoVersionGuardMinorAllowsPatch(t *testing.T) {
	project := entities.UpdateProject{
		Name:      "test",
		Path:      writeGoMod(t, "1.27.1"),
		GoMod:     &entities.GoModConfig{UpdateStrategy: entities.StrategyMinor},
		GoVersion: &entities.GoVersionConfig{Version: "1.27.5"},
	}

	change, err := serviceWithReleases("1.27.5", "1.27.1").PlanGoVersion(project, entities.StrategyMinor, false)
	if err != nil {
		t.Fatalf("PlanGoVersion() error = %v", err)
	}

	if change.Status != StatusUpdate || change.Target != "1.27.5" {
		t.Errorf("unexpected change: %+v", change)
	}
}

func TestPlanGoVersionNoGuardWhenNoGoMod(t *testing.T) {
	project := entities.UpdateProject{
		Name:      "test",
		Path:      writeGoMod(t, "1.24.0"),
		GoVersion: &entities.GoVersionConfig{Version: "1.27.1"},
	}

	change, err := serviceWithReleases("1.27.4", "1.27.1").PlanGoVersion(project, entities.StrategyPatch, false)
	if err != nil {
		t.Fatalf("PlanGoVersion() error = %v", err)
	}

	if change.Status != StatusUpdate || change.Target != "1.27.1" {
		t.Errorf("unexpected change: %+v", change)
	}
}

func TestPlanGoVersionVerifyNone(t *testing.T) {
	project := entities.UpdateProject{
		Name: "test",
		Path: writeGoMod(t, "1.27.1"),
		GoVersion: &entities.GoVersionConfig{
			Target: "1.28.0",
			Verify: entities.VerifyNone,
		},
	}

	change, err := New().PlanGoVersion(project, entities.StrategyPatch, false)
	if err != nil {
		t.Fatalf("PlanGoVersion() error = %v", err)
	}

	if change.Status != StatusUpdate || change.Target != "1.28.0" {
		t.Errorf("unexpected change: %+v", change)
	}
}
