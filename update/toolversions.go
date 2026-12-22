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

// readToolVersion returns the version pinned for a tool in .tool-versions,
// or "" when the file or the tool line does not exist.
func readToolVersion(projectPath, tool string) string {
	content, err := os.ReadFile(toolVersionsPath(projectPath))
	if err != nil {
		return ""
	}

	for _, line := range strings.Split(string(content), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 && fields[0] == tool {
			return fields[1]
		}
	}

	return ""
}

// setToolVersion rewrites the "<tool> <version>" line of .tool-versions to the
// given version, preserving every other line. It returns false when the file
// does not exist or has no such tool line.
func setToolVersion(projectPath, tool, version string) (bool, error) {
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
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 && fields[0] == tool {
			lines[i] = tool + " " + version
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

// setToolVersionsGoVersion is kept for backwards compatibility.
func setToolVersionsGoVersion(projectPath, version string) (bool, error) {
	return setToolVersion(projectPath, "golang", version)
}
