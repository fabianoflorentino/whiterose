package projects

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fabianoflorentino/whiterose/internal/domain/entities"
)

func TestLoad(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "projects.yaml")
	content := `projects:
  - name: alpha
    path: /data/projects/alpha
    group: go-tools
    tags: [cli, core]
  - name: beta
    path: /data/projects/beta
`
	if err := os.WriteFile(configPath, []byte(content), 0644); err != nil {
		t.Fatalf("failed to write config: %v", err)
	}

	loaded, err := Load(configPath)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(loaded) != 2 {
		t.Fatalf("len = %d, want 2", len(loaded))
	}
	if loaded[0].Name != "alpha" || loaded[0].Group != "go-tools" {
		t.Errorf("unexpected first project: %+v", loaded[0])
	}
	if len(loaded[0].Tags) != 2 || loaded[0].Tags[0] != "cli" {
		t.Errorf("unexpected tags: %v", loaded[0].Tags)
	}
}

func TestLoadErrors(t *testing.T) {
	if _, err := Load(""); err == nil {
		t.Error("expected error for empty path")
	}

	if _, err := Load(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Error("expected error for missing file")
	}
}

func TestLoadMissingConfigShowsExample(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "missing.yaml"))
	if !errors.Is(err, ErrConfigNotFound) {
		t.Fatalf("error = %v, want ErrConfigNotFound", err)
	}
	if !strings.Contains(err.Error(), ExampleConfig) {
		t.Errorf("error does not contain an example config:\n%s", err)
	}
}

func TestLoadEmptyConfig(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "projects.yaml")
	if err := os.WriteFile(configPath, []byte("projects: []\n"), 0644); err != nil {
		t.Fatalf("failed to write config: %v", err)
	}

	_, err := Load(configPath)
	if !errors.Is(err, ErrNoProjects) {
		t.Fatalf("error = %v, want ErrNoProjects", err)
	}
	if !strings.Contains(err.Error(), "Add at least one project") {
		t.Errorf("unexpected error message:\n%s", err)
	}
}

func TestCollectMissingPath(t *testing.T) {
	statuses := Collect([]entities.Project{{Name: "ghost", Path: filepath.Join(t.TempDir(), "nope")}})

	if len(statuses) != 1 {
		t.Fatalf("len = %d, want 1", len(statuses))
	}
	if statuses[0].Error != "path not found" {
		t.Errorf("Error = %q, want %q", statuses[0].Error, "path not found")
	}
}

func TestCollectGitRepo(t *testing.T) {
	dir := initRepo(t)

	if err := os.WriteFile(filepath.Join(dir, "untracked.txt"), []byte("x"), 0644); err != nil {
		t.Fatalf("failed to create untracked file: %v", err)
	}

	statuses := Collect([]entities.Project{{Name: "repo", Path: dir}})
	if len(statuses) != 1 {
		t.Fatalf("len = %d, want 1", len(statuses))
	}

	status := statuses[0]
	if status.Error != "" {
		t.Errorf("unexpected error: %s", status.Error)
	}
	if status.Branch == "" {
		t.Error("expected a branch")
	}
	if status.Dirty != 1 {
		t.Errorf("Dirty = %d, want 1", status.Dirty)
	}
	if status.Upstream != "" || status.Ahead != 0 || status.Behind != 0 {
		t.Errorf("unexpected upstream state: %+v", status)
	}
}

func TestPrintTable(t *testing.T) {
	var buf bytes.Buffer
	PrintTable(&buf, []Status{{Name: "alpha", Branch: "main", Dirty: 2, Behind: 1, Upstream: "origin/main"}})

	output := buf.String()
	for _, want := range []string{"PROJECT", "BRANCH", "alpha", "origin/main", "ok"} {
		if !strings.Contains(output, want) {
			t.Errorf("output missing %q:\n%s", want, output)
		}
	}
}

func initRepo(t *testing.T) string {
	t.Helper()

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	dir := t.TempDir()
	runGit(t, dir, "init", "-q")
	runGit(t, dir, "config", "user.email", "test@example.com")
	runGit(t, dir, "config", "user.name", "Test")

	if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("hello"), 0644); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}

	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "initial")

	return dir
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()

	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
}
