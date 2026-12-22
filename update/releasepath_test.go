package update

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fabianoflorentino/whiterose/internal/domain/entities"
	"github.com/fabianoflorentino/whiterose/mocks"
)

func writeWorkflow(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	wfDir := filepath.Join(dir, ".github", "workflows")
	if err := os.MkdirAll(wfDir, 0755); err != nil {
		t.Fatalf("failed to create workflows dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wfDir, "ci.yml"), []byte(content), 0644); err != nil {
		t.Fatalf("failed to write workflow: %v", err)
	}
	return dir
}

const golangciLintWorkflow = `name: CI
jobs:
  lint:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - name: golangci-lint
        uses: golangci/golangci-lint-action@v9
        with:
          version: v2.12.2
          args: --timeout=5m
`

func TestFindStepVersion(t *testing.T) {
	if v, ok := findStepVersion(golangciLintWorkflow, golangciLintAction, golangciLintVersionKey); !ok || v != "v2.12.2" {
		t.Errorf("findStepVersion = %q, %v; want v2.12.2, true", v, ok)
	}
}

func TestSetStepVersion(t *testing.T) {
	out, changed := setStepVersion(golangciLintWorkflow, golangciLintAction, golangciLintVersionKey, "v2.16.0")
	if !changed {
		t.Error("setStepVersion: expected change")
	}
	if !strings.Contains(out, "version: v2.16.0") {
		t.Errorf("setStepVersion did not rewrite version:\n%s", out)
	}
	if strings.Contains(out, "v2.12.2") {
		t.Errorf("setStepVersion left old version:\n%s", out)
	}
}

func TestSetStepVersionHugo(t *testing.T) {
	wf := `      - uses: peaceiris/actions-hugo@v3
        with:
          hugo-version: "0.158.0"
`
	out, changed := setStepVersion(wf, hugoAction, hugoVersionKey, "0.173.0")
	if !changed {
		t.Fatal("expected change")
	}
	if !strings.Contains(out, `hugo-version: 0.173.0`) {
		t.Errorf("hugo version not rewritten:\n%s", out)
	}
}

func TestPlanGolangciLint(t *testing.T) {
	dir := writeWorkflow(t, golangciLintWorkflow)
	project := entities.UpdateProject{
		Name:         "test",
		Path:         dir,
		GolangciLint: &entities.GolangciLintConfig{Version: "v2.16.0"},
	}

	change, err := New().PlanGolangciLint(project)
	if err != nil {
		t.Fatalf("PlanGolangciLint() error = %v", err)
	}
	if change.Current != "v2.12.2" || change.Target != "v2.16.0" || change.Status != StatusUpdate {
		t.Errorf("unexpected change: %+v", change)
	}
}

func TestSplitTag(t *testing.T) {
	tests := []struct {
		tag, version, suffix string
	}{
		{"1.26-alpine3.23", "1.26", "-alpine3.23"},
		{"0.158.0", "0.158.0", ""},
		{"nonroot", "", "nonroot"},
		{"1.27-trixie", "1.27", "-trixie"},
	}
	for _, tt := range tests {
		v, s := splitTag(tt.tag)
		if v != tt.version || s != tt.suffix {
			t.Errorf("splitTag(%q) = (%q, %q), want (%q, %q)", tt.tag, v, s, tt.version, tt.suffix)
		}
	}
}

func TestSetDockerImageTags(t *testing.T) {
	dockerfile := `FROM golang:1.26-alpine3.23 AS build
FROM golang:1.26-trixie AS other
FROM alpine:3.20
`
	refs := []string{"golang:1.27.5-alpine3.23", "alpine:3.24.1"}
	out, changed := setDockerImageTags(dockerfile, refs)
	if changed != 2 {
		t.Errorf("changed = %d, want 2", changed)
	}
	if !strings.Contains(out, "golang:1.27.5-alpine3.23") {
		t.Errorf("alpine golang image not updated:\n%s", out)
	}
	if !strings.Contains(out, "golang:1.26-trixie") {
		t.Errorf("trixie golang image should not be touched:\n%s", out)
	}
	if !strings.Contains(out, "alpine:3.24.1") {
		t.Errorf("alpine image not updated:\n%s", out)
	}
}

func TestPlanDockerImages(t *testing.T) {
	dir := t.TempDir()
	dockerfile := "FROM golang:1.26-alpine3.23 AS build\nFROM alpine:3.20\n"
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte(dockerfile), 0644); err != nil {
		t.Fatalf("failed to write Dockerfile: %v", err)
	}

	project := entities.UpdateProject{
		Name: "test",
		Path: dir,
		DockerImage: &entities.DockerImageConfig{
			Images: []string{"golang:1.27.5-alpine3.23", "alpine:3.24.1"},
		},
	}

	change, err := New().PlanDockerImage(project, entities.StrategyMinor, false)
	if err != nil {
		t.Fatalf("PlanDockerImage() error = %v", err)
	}
	if change.Status != StatusUpdate {
		t.Errorf("Status = %q, want update", change.Status)
	}
	if !strings.Contains(change.Target, "golang:1.27.5-alpine3.23") || !strings.Contains(change.Target, "alpine:3.24.1") {
		t.Errorf("unexpected target: %+v", change)
	}
}

func TestPlanHugo(t *testing.T) {
	dir := writeWorkflow(t, `      - uses: peaceiris/actions-hugo@v3
        with:
          hugo-version: "0.158.0"
`)
	project := entities.UpdateProject{
		Name: "test",
		Path: dir,
		Hugo: &entities.HugoConfig{Version: "0.173.0"},
	}

	change, err := New().PlanHugo(project)
	if err != nil {
		t.Fatalf("PlanHugo() error = %v", err)
	}
	if change.Current != "0.158.0" || change.Target != "0.173.0" {
		t.Errorf("unexpected change: %+v", change)
	}
}

func TestParseGovulnFindings(t *testing.T) {
	out := `{"config":{"protocol_version":"v1.0.0"}}
{"finding":{"osv":"GO-2026-7051","fixed_version":"v0.64.0","trace":[{"module":"golang.org/x/net","version":"v0.62.0"}]}}
{"finding":{"osv":"GO-2026-7052","fixed_version":"v0.64.0","trace":[{"module":"golang.org/x/net","version":"v0.62.0"}]}}
{"finding":{"osv":"GO-2026-5932","fixed_version":"v0.58.1-0.20261009181718-2f1f834330b2","trace":[{"module":"golang.org/x/crypto","version":"v0.58.0"}]}}
`
	findings := parseGovulnFindings(out)
	if len(findings) != 2 {
		t.Fatalf("len(findings) = %d, want 2", len(findings))
	}
	if findings[0].Module != "golang.org/x/net" || findings[0].FixedVersion != "v0.64.0" {
		t.Errorf("unexpected finding[0]: %+v", findings[0])
	}
	if findings[1].Module != "golang.org/x/crypto" {
		t.Errorf("unexpected finding[1]: %+v", findings[1])
	}
}

func TestPlanSecurity(t *testing.T) {
	dir := writeGoMod(t, "1.27.1")

	govulnOut := `{"finding":{"osv":"GO-2026-7051","fixed_version":"v0.64.0","trace":[{"module":"golang.org/x/net","version":"v0.62.0"}]}}
`
	service := New()
	service.executor = &mocks.MockCommandExecutor{
		RunFunc: func(cmd string, args ...string) (string, error) {
			if cmd == "go" && len(args) > 0 && args[0] == "run" {
				return govulnOut, nil
			}
			return "", nil
		},
	}

	project := entities.UpdateProject{
		Name:         "test",
		Path:         dir,
		Dependencies: &entities.DependenciesConfig{Security: true},
	}

	change, err := service.PlanSecurity(project)
	if err != nil {
		t.Fatalf("PlanSecurity() error = %v", err)
	}
	if change.Status != StatusUpdate {
		t.Errorf("Status = %q, want update", change.Status)
	}
	if !strings.Contains(change.Target, "golang.org/x/net@v0.64.0") {
		t.Errorf("unexpected target: %+v", change)
	}
}

func TestResolveImageTag(t *testing.T) {
	tags := []string{"1.27.5-alpine", "1.27.5-bookworm", "1.27.4-alpine3.23", "1.27-alpine"}

	tests := []struct {
		name            string
		version, suffix string
		want            string
	}{
		{"exact suffix", "1.27.4", "-alpine3.23", "1.27.4-alpine3.23"},
		{"exact version", "1.27-alpine", "", "1.27-alpine"},
		{"fallback shortest", "1.27.5", "-alpine3.23", "1.27.5-alpine"},
		{"no match", "1.28.0", "-alpine3.23", ""},
		{"empty version", "", "-alpine", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveImageTag(tags, tt.version, tt.suffix); got != tt.want {
				t.Errorf("resolveImageTag(%q, %q) = %q, want %q", tt.version, tt.suffix, got, tt.want)
			}
		})
	}
}

func TestDeriveImageTagResolved(t *testing.T) {
	service := New()
	service.SetHTTPClient(&mocks.MockHTTPClient{
		DoFunc: func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: 200,
				Body: io.NopCloser(strings.NewReader(
					`{"results":[{"name":"1.27.5-alpine"},{"name":"1.27.5-bookworm"},{"name":"1.27.4-alpine3.23"}]}`,
				)),
			}, nil
		},
	})

	got := service.deriveImageTagResolved("golang:1.26-alpine3.23", "golang", "1.27.5")
	if got != "golang:1.27.5-alpine" {
		t.Errorf("deriveImageTagResolved = %q, want golang:1.27.5-alpine", got)
	}
}

func TestDeriveImageTagResolvedFallbackOffline(t *testing.T) {
	service := New()
	service.SetHTTPClient(&mocks.MockHTTPClient{
		DoFunc: func(req *http.Request) (*http.Response, error) {
			return nil, errors.New("network down")
		},
	})

	got := service.deriveImageTagResolved("golang:1.27-alpine", "golang", "1.27.5")
	if got != "golang:1.27.5-alpine" {
		t.Errorf("deriveImageTagResolved = %q, want naive fallback golang:1.27.5-alpine", got)
	}
}

func TestPlanDockerImageUsesValidatedTag(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "Dockerfile"), []byte("FROM golang:1.26-alpine3.23\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module example.com/test\n\ngo 1.26.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, ".tool-versions"), []byte("golang 1.26.0\n"), 0644); err != nil {
		t.Fatal(err)
	}

	service := New()
	service.SetHTTPClient(&mocks.MockHTTPClient{
		DoFunc: func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: 200,
				Body: io.NopCloser(strings.NewReader(
					`{"results":[{"name":"1.27.5-alpine"},{"name":"1.27.5-bookworm"}]}`,
				)),
			}, nil
		},
	})

	change, err := service.PlanDockerImage(entities.UpdateProject{
		Name:        "test",
		Path:        tmp,
		GoVersion:   &entities.GoVersionConfig{Version: "go1.27.5"},
		DockerImage: &entities.DockerImageConfig{UpdateStrategy: "patch"},
	}, "patch", false)
	if err != nil {
		t.Fatalf("PlanDockerImage failed: %v", err)
	}
	if change.Target != "golang:1.27.5-alpine" {
		t.Fatalf("expected golang:1.27.5-alpine, got %s", change.Target)
	}
}

func TestPlanSecurityDisabled(t *testing.T) {
	project := entities.UpdateProject{
		Name:         "test",
		Path:         writeGoMod(t, "1.27.1"),
		Dependencies: &entities.DependenciesConfig{Security: false},
	}

	change, err := New().PlanSecurity(project)
	if err != nil {
		t.Fatalf("PlanSecurity() error = %v", err)
	}
	if change.Status != StatusUpToDate {
		t.Errorf("Status = %q, want up-to-date", change.Status)
	}
}
