package update

import (
	"os"
	"path/filepath"
	"strings"
)

const toolVersionsFile = ".tool-versions"

func toolVersionsPath(projectPath string) string {
	return filepath.Join(projectPath, toolVersionsFile)
}

// setToolVersionsGoVersion rewrites the "golang" line of .tool-versions to the
// given version, preserving every other line (k6, golangci-lint, hugo, ...).
// It returns false when the file does not exist or has no golang line.
func setToolVersionsGoVersion(projectPath, version string) (bool, error) {
	path := toolVersionsPath(projectPath)

	content, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}

	lines := strings.Split(string(content), "\n")
	updated := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) >= 2 && fields[0] == "golang" {
			lines[i] = "golang " + version
			updated = true
		}
	}

	if !updated {
		return false, nil
	}

	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0644); err != nil {
		return false, err
	}

	return true, nil
}
