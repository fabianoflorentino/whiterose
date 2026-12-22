package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetToolVersionsGoVersion(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".tool-versions")

	content := "golang 1.26.2\nk6 1.7.1\ngolangci-lint 2.10.1\n"
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("failed to create .tool-versions: %v", err)
	}

	updated, err := setToolVersionsGoVersion(dir, "1.27.5")
	if err != nil {
		t.Fatalf("setToolVersionsGoVersion() error = %v", err)
	}
	if !updated {
		t.Error("expected updated = true")
	}

	data, _ := os.ReadFile(path)
	out := string(data)
	if !strings.Contains(out, "golang 1.27.5") {
		t.Errorf(".tool-versions missing updated golang line: %s", out)
	}
	if !strings.Contains(out, "k6 1.7.1") {
		t.Errorf(".tool-versions dropped k6 line: %s", out)
	}
	if !strings.Contains(out, "golangci-lint 2.10.1") {
		t.Errorf(".tool-versions dropped golangci-lint line: %s", out)
	}
}

func TestSetToolVersionsGoVersionMissingFile(t *testing.T) {
	updated, err := setToolVersionsGoVersion(t.TempDir(), "1.27.5")
	if err != nil {
		t.Fatalf("setToolVersionsGoVersion() error = %v", err)
	}
	if updated {
		t.Error("expected updated = false for missing file")
	}
}

func TestSetToolVersionsGoVersionNoGolangLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".tool-versions")

	if err := os.WriteFile(path, []byte("hugo 0.164.0\n"), 0644); err != nil {
		t.Fatalf("failed to create .tool-versions: %v", err)
	}

	updated, err := setToolVersionsGoVersion(dir, "1.27.5")
	if err != nil {
		t.Fatalf("setToolVersionsGoVersion() error = %v", err)
	}
	if updated {
		t.Error("expected updated = false when no golang line")
	}
}
