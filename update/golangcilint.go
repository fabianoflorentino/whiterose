package update

import (
	"fmt"
	"strings"

	"github.com/fabianoflorentino/whiterose/internal/domain/entities"
)

const (
	golangciLintAction     = "golangci/golangci-lint-action"
	golangciLintVersionKey = "version"
)

// PlanGolangciLint returns the golangci-lint version change for a project.
func (s *UpdateService) PlanGolangciLint(project entities.UpdateProject) (PlannedChange, error) {
	if project.GolangciLint == nil {
		return newChange(project, "golangci-lint", "", ""), nil
	}

	target := strings.TrimSpace(project.GolangciLint.Version)
	if target == "" {
		return PlannedChange{}, fmt.Errorf("golangciLint.version not configured for %s", project.Name)
	}

	current := workflowVersion(project.Path, golangciLintAction, golangciLintVersionKey)
	return newChange(project, "golangci-lint", current, target), nil
}

// UpdateGolangciLint aligns the golangci-lint version in the project's CI
// workflows to the configured target.
func (s *UpdateService) UpdateGolangciLint(project entities.UpdateProject, dryRun bool) error {
	change, err := s.PlanGolangciLint(project)
	if err != nil {
		return err
	}

	if dryRun {
		fmt.Printf("[DRY RUN] Would update golangci-lint in %s: %s -> %s\n", project.Name, change.Current, change.Target)
		return nil
	}

	if change.Status == StatusUpToDate {
		return nil
	}

	if _, err := setWorkflowVersions(project.Path, golangciLintAction, golangciLintVersionKey, change.Target); err != nil {
		return fmt.Errorf("failed to update golangci-lint: %w", err)
	}

	fmt.Printf("Updated golangci-lint in %s: %s -> %s\n", project.Name, change.Current, change.Target)
	return nil
}
