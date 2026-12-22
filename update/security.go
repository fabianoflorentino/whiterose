package update

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/fabianoflorentino/whiterose/internal/domain/entities"
)

type dependencyFinding struct {
	Module       string
	FoundVersion string
	FixedVersion string
}

// runGovulncheck runs govulncheck against the project and returns its JSON
// output.
func (s *UpdateService) runGovulncheck(projectPath string) (string, error) {
	return s.runInDir(projectPath, "go", "run", "golang.org/x/vuln/cmd/govulncheck@latest", "-json", "./...")
}

// parseGovulnFindings extracts the affected modules and their fixed versions
// from the govulncheck JSON stream, deduplicating by module.
func parseGovulnFindings(out string) []dependencyFinding {
	dec := json.NewDecoder(strings.NewReader(out))

	seen := map[string]dependencyFinding{}
	var order []string

	for {
		var obj struct {
			Finding *struct {
				FixedVersion string `json:"fixed_version"`
				Trace        []struct {
					Module  string `json:"module"`
					Version string `json:"version"`
				} `json:"trace"`
			} `json:"finding"`
		}

		if err := dec.Decode(&obj); err != nil {
			break
		}

		if obj.Finding == nil || obj.Finding.FixedVersion == "" || len(obj.Finding.Trace) == 0 {
			continue
		}

		mod := obj.Finding.Trace[0].Module
		if mod == "" {
			continue
		}

		if _, ok := seen[mod]; !ok {
			order = append(order, mod)
		}
		seen[mod] = dependencyFinding{
			Module:       mod,
			FoundVersion: obj.Finding.Trace[0].Version,
			FixedVersion: obj.Finding.FixedVersion,
		}
	}

	findings := make([]dependencyFinding, 0, len(order))
	for _, mod := range order {
		findings = append(findings, seen[mod])
	}
	return findings
}

func (s *UpdateService) securityFindings(project entities.UpdateProject) ([]dependencyFinding, error) {
	out, err := s.runGovulncheck(project.Path)
	if err != nil {
		return nil, err
	}
	return parseGovulnFindings(out), nil
}

// PlanSecurity returns the dependency vulnerability remediation for a project.
func (s *UpdateService) PlanSecurity(project entities.UpdateProject) (PlannedChange, error) {
	if project.Dependencies == nil || !project.Dependencies.Security {
		return newChange(project, "dependencies", "", ""), nil
	}

	findings, err := s.securityFindings(project)
	if err != nil {
		return PlannedChange{}, fmt.Errorf("failed to scan dependencies: %w", err)
	}

	if len(findings) == 0 {
		return newChange(project, "dependencies", "", ""), nil
	}

	var currents, targets []string
	for _, f := range findings {
		currents = append(currents, f.Module+"@"+f.FoundVersion)
		targets = append(targets, f.Module+"@"+f.FixedVersion)
	}

	return newChange(project, "dependencies", strings.Join(currents, ", "), strings.Join(targets, ", ")), nil
}

// UpdateSecurity upgrades the vulnerable modules to their fixed versions.
func (s *UpdateService) UpdateSecurity(project entities.UpdateProject, dryRun bool) error {
	change, err := s.PlanSecurity(project)
	if err != nil {
		return err
	}

	if dryRun {
		fmt.Printf("[DRY RUN] Would update dependencies in %s: %s -> %s\n", project.Name, change.Current, change.Target)
		return nil
	}

	if change.Status == StatusUpToDate {
		return nil
	}

	findings, err := s.securityFindings(project)
	if err != nil {
		return err
	}

	for _, f := range findings {
		if _, err := s.runInDir(project.Path, "go", "get", f.Module+"@"+f.FixedVersion); err != nil {
			return fmt.Errorf("go get %s@%s: %w", f.Module, f.FixedVersion, err)
		}
	}

	if err := s.runGoModTidy(project.Path); err != nil {
		return fmt.Errorf("failed to run go mod tidy: %w", err)
	}

	fmt.Printf("Updated dependencies in %s: %s\n", project.Name, change.Target)
	return nil
}
