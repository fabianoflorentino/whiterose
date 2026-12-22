package update

import (
	"os"
	"path/filepath"
	"strings"
)

// workflowFiles returns the CI workflow YAML files under .github/workflows.
func workflowFiles(projectPath string) ([]string, error) {
	dir := filepath.Join(projectPath, ".github", "workflows")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var files []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasSuffix(name, ".yml") || strings.HasSuffix(name, ".yaml") {
			files = append(files, filepath.Join(dir, name))
		}
	}
	return files, nil
}

// stepVersionLine finds, starting at the line containing usesSubstr, the line
// inside the step's with: block that holds the given version key. It returns
// the line index and its value.
func stepVersionLine(lines []string, from int, usesSubstr, versionKey string) (int, string, bool) {
	indent := len(lines[from]) - len(strings.TrimLeft(lines[from], " \t"))

	for j := from + 1; j < len(lines); j++ {
		line := lines[j]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		lineIndent := len(line) - len(strings.TrimLeft(line, " \t"))
		if strings.HasPrefix(trimmed, "-") {
			if lineIndent <= indent {
				break
			}
		}
		if !strings.HasPrefix(trimmed, versionKey+":") {
			continue
		}
		value := strings.TrimSpace(strings.TrimPrefix(trimmed, versionKey+":"))
		value = strings.Trim(value, `"'`)
		return j, value, true
	}

	return -1, "", false
}

// findStepVersion scans a workflow file for a step whose "uses:" matches the
// given substring, returning the value of the given version key.
func findStepVersion(content, usesSubstr, versionKey string) (string, bool) {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		if !strings.Contains(line, usesSubstr) {
			continue
		}
		if _, value, ok := stepVersionLine(lines, i, usesSubstr, versionKey); ok {
			return value, true
		}
	}
	return "", false
}

// setStepVersion rewrites the version key value of every step whose "uses:"
// matches usesSubstr, returning the new content and whether it changed.
func setStepVersion(content, usesSubstr, versionKey, newVersion string) (string, bool) {
	lines := strings.Split(content, "\n")
	changed := false

	for i := range lines {
		if !strings.Contains(lines[i], usesSubstr) {
			continue
		}
		idx, _, ok := stepVersionLine(lines, i, usesSubstr, versionKey)
		if !ok {
			continue
		}
		indent := lines[idx][:len(lines[idx])-len(strings.TrimLeft(lines[idx], " \t"))]
		lines[idx] = indent + versionKey + ": " + newVersion
		changed = true
	}

	return strings.Join(lines, "\n"), changed
}

// setWorkflowVersions applies setStepVersion across every workflow file and
// returns how many files changed.
func setWorkflowVersions(projectPath, usesSubstr, versionKey, newVersion string) (int, error) {
	files, err := workflowFiles(projectPath)
	if err != nil {
		return 0, err
	}

	changed := 0
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			return changed, err
		}
		newContent, didChange := setStepVersion(string(content), usesSubstr, versionKey, newVersion)
		if !didChange {
			continue
		}
		if err := os.WriteFile(file, []byte(newContent), 0644); err != nil {
			return changed, err
		}
		changed++
	}
	return changed, nil
}

// workflowVersion returns the first version found for the given action across
// the project's workflow files, or "".
func workflowVersion(projectPath, usesSubstr, versionKey string) string {
	files, err := workflowFiles(projectPath)
	if err != nil {
		return ""
	}
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		if value, ok := findStepVersion(string(content), usesSubstr, versionKey); ok {
			return value
		}
	}
	return ""
}
