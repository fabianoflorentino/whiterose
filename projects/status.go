package projects

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/fabianoflorentino/whiterose/internal/domain/entities"
)

// Status is the git state of a single managed project.
type Status struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Branch   string `json:"branch"`
	Upstream string `json:"upstream,omitempty"`
	Dirty    int    `json:"dirty"`
	Ahead    int    `json:"ahead"`
	Behind   int    `json:"behind"`
	Error    string `json:"error,omitempty"`
}

// Collect inspects every project and returns its git status.
func Collect(list []entities.Project) []Status {
	statuses := make([]Status, 0, len(list))
	for _, project := range list {
		statuses = append(statuses, collectOne(project))
	}
	return statuses
}

func collectOne(project entities.Project) Status {
	status := Status{Name: project.Name, Path: project.Path}
	if status.Name == "" {
		status.Name = project.Path
	}

	if project.Path == "" {
		status.Error = "path is empty"
		return status
	}

	info, err := os.Stat(project.Path)
	if err != nil || !info.IsDir() {
		status.Error = "path not found"
		return status
	}

	branch, err := git(project.Path, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		status.Error = "not a git repository"
		return status
	}
	status.Branch = branch

	if upstream, err := git(project.Path, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"); err == nil {
		status.Upstream = upstream
	}

	if status.Upstream != "" {
		if counts, err := git(project.Path, "rev-list", "--left-right", "--count", status.Upstream+"...HEAD"); err == nil {
			fields := strings.Fields(counts)
			if len(fields) == 2 {
				status.Behind, _ = strconv.Atoi(fields[0])
				status.Ahead, _ = strconv.Atoi(fields[1])
			}
		}
	}

	dirty, err := git(project.Path, "status", "--porcelain")
	if err != nil {
		status.Error = "failed to read git status"
		return status
	}
	if dirty != "" {
		status.Dirty = len(strings.Split(dirty, "\n"))
	}

	return status
}

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}
