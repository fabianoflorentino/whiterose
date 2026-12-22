package update

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/fabianoflorentino/whiterose/internal/domain/entities"
)

const (
	hugoAction      = "peaceiris/actions-hugo"
	hugoVersionKey  = "hugo-version"
	hugoImageSubstr = "hugo"
)

// hugoCurrentVersion returns the Hugo version pinned in the project, looking
// first at .tool-versions, then the Dockerfile, then CI workflows.
func hugoCurrentVersion(project entities.UpdateProject) string {
	if v := readToolVersion(project.Path, "hugo"); v != "" {
		return v
	}

	if content, err := os.ReadFile(filepath.Join(project.Path, "Dockerfile")); err == nil {
		if v := findDockerImageVersion(string(content), hugoImageSubstr); v != "" {
			return v
		}
	}

	return workflowVersion(project.Path, hugoAction, hugoVersionKey)
}

// PlanHugo returns the Hugo version change for a project.
func (s *UpdateService) PlanHugo(project entities.UpdateProject) (PlannedChange, error) {
	if project.Hugo == nil {
		return newChange(project, "hugo", "", ""), nil
	}

	target := strings.TrimSpace(project.Hugo.Version)
	if target == "" {
		return PlannedChange{}, fmt.Errorf("hugo.version not configured for %s", project.Name)
	}

	return newChange(project, "hugo", hugoCurrentVersion(project), target), nil
}

// UpdateHugo aligns every Hugo version reference (.tool-versions, Dockerfile
// image and CI workflow) to the configured target.
func (s *UpdateService) UpdateHugo(project entities.UpdateProject, dryRun bool) error {
	change, err := s.PlanHugo(project)
	if err != nil {
		return err
	}

	if dryRun {
		fmt.Printf("[DRY RUN] Would update Hugo in %s: %s -> %s\n", project.Name, change.Current, change.Target)
		return nil
	}

	if change.Status == StatusUpToDate {
		return nil
	}

	if _, err := setToolVersion(project.Path, "hugo", change.Target); err != nil {
		return fmt.Errorf("failed to update .tool-versions: %w", err)
	}

	dockerfilePath := filepath.Join(project.Path, "Dockerfile")
	if content, err := os.ReadFile(dockerfilePath); err == nil {
		newContent, _ := setDockerImageVersions(string(content), hugoImageSubstr, change.Target)
		if string(content) != newContent {
			if err := os.WriteFile(dockerfilePath, []byte(newContent), 0644); err != nil {
				return fmt.Errorf("failed to update Dockerfile: %w", err)
			}
		}
	}

	if _, err := setWorkflowVersions(project.Path, hugoAction, hugoVersionKey, change.Target); err != nil {
		return fmt.Errorf("failed to update Hugo in CI workflows: %w", err)
	}

	fmt.Printf("Updated Hugo in %s: %s -> %s\n", project.Name, change.Current, change.Target)
	return nil
}
