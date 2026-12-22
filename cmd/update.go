/*
Copyright © 2025 NAME HERE <EMAIL ADDRESS>
*/
package cmd

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/fabianoflorentino/whiterose/internal/domain/entities"
	"github.com/fabianoflorentino/whiterose/update"
	"github.com/spf13/cobra"
)

var (
	updateGoMod          bool
	updateGoVersion      bool
	updateDockerImage    bool
	updatePackages       bool
	updateGolangciLint   bool
	updateHugo           bool
	updateSecurity       bool
	updateMajor          bool
	updateConfigPath     string
	updateList           bool
	updatePR             bool
	updateReport         bool
	updateDryRun         bool
	updateBase           string
	updateNoPush         bool
	updateNoBranch       bool
	updateAllowDowngrade bool
	updateOffline        bool
	updateRefresh        bool
)

var updateCmd = &cobra.Command{
	Use:   "update",
	Short: "Atualiza dependências e versões de projetos",
	Long: `The 'update' command automatically updates dependencies and versions.

Supported updates:
- --go-mod: Update go.mod dependencies
- --go-version: Update Go version in go.mod
- --docker-image: Update base Docker image
- --packages: Update Go packages to latest versions

Update strategies:
- Minor/patch: Automatic (no confirmation)
- Major: Requires confirmation to avoid breaking changes

The command will:
1. Load projects from config file
2. Update specified components
3. Create a new branch
4. Commit changes
5. Push to origin for PR creation
`,
	Run: func(cmd *cobra.Command, args []string) {
		if updateList || updateReport {
			runListVersions()
			if updateReport {
				runCreateReportPR()
			}
			return
		}

		if !updateGoMod && !updateGoVersion && !updateDockerImage && !updatePackages &&
			!updateGolangciLint && !updateHugo && !updateSecurity {
			fmt.Println("Error: specify at least one update flag (--go-version, --docker-image, --golangci-lint, --hugo, --security, --packages)")
			os.Exit(1)
		}

		if updateMajor {
			if !confirmMajorUpdate() {
				fmt.Println("Update cancelled.")
				os.Exit(0)
			}
		}

		service := update.New()
		service.SetPush(!updateNoPush)
		service.SetNoBranch(updateNoBranch)
		service.ConfigureReleases(updateOffline, updateRefresh)

		projects, err := service.LoadUpdateConfig(updateConfigPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
			os.Exit(1)
		}

		if updateDryRun && (updateGoMod || updateGoVersion || updateDockerImage) {
			runDryRunPlan(service, projects)
			return
		}

		for _, project := range projects {
			fmt.Printf("\n--- Updating %s ---\n", project.Name)

			if dirty, err := service.DirtyTargetFiles(project); err == nil && len(dirty) > 0 {
				fmt.Fprintf(os.Stderr, "Skipping %s: update targets already modified: %s\n", project.Name, strings.Join(dirty, "; "))
				continue
			}

			var changes []string
			var err error

			if (updateGoMod || updateGoVersion) && project.GoVersion != nil {
				parsedStrategy := entities.ParseUpdateStrategy(project.GoVersion.UpdateStrategy.String())
				change, planErr := service.PlanGoVersion(project, parsedStrategy, updateMajor)
				if planErr != nil {
					fmt.Fprintf(os.Stderr, "Error updating Go version: %v\n", planErr)
					continue
				}
				if change.Status == update.StatusDowngrade && !updateAllowDowngrade {
					if !confirmDowngrade(project.Name, change.Current, change.Target) {
						fmt.Printf("Keeping %s for %s (downgrade not confirmed)\n", change.Current, project.Name)
						change.Status = update.StatusUpToDate
					}
				}

				switch change.Status {
				case update.StatusUpToDate:
				case update.StatusBlocked:
					fmt.Printf("Skipping %s: Go %q is blocked by update strategy\n", project.Name, change.Target)
				case update.StatusUnreleased, update.StatusUnverified:
					fmt.Printf("Skipping %s: Go %q is %s\n", project.Name, change.Target, change.Status)
				default:
					if err := service.UpdateGoVersion(project, parsedStrategy, updateMajor, updateDryRun); err != nil {
						fmt.Fprintf(os.Stderr, "Error updating Go version: %v\n", err)
						continue
					}
					changes = append(changes, "Updated Go version")
				}
			}

			if updateDockerImage && project.DockerImage != nil {
				parsedStrategy := entities.ParseUpdateStrategy(project.DockerImage.UpdateStrategy.String())
				change, planErr := service.PlanDockerImage(project, parsedStrategy, updateMajor)
				if planErr != nil {
					fmt.Fprintf(os.Stderr, "Error updating Docker image: %v\n", planErr)
					continue
				}
				if change.Status != "up-to-date" {
					if err := service.UpdateDockerImage(project, parsedStrategy, updateMajor, updateDryRun); err != nil {
						fmt.Fprintf(os.Stderr, "Error updating Docker image: %v\n", err)
						continue
					}
					changes = append(changes, "Updated Docker base image")
				}
			}

			if updateGolangciLint && project.GolangciLint != nil {
				change, planErr := service.PlanGolangciLint(project)
				if planErr != nil {
					fmt.Fprintf(os.Stderr, "Error updating golangci-lint: %v\n", planErr)
					continue
				}
				if change.Status != update.StatusUpToDate {
					if err := service.UpdateGolangciLint(project, updateDryRun); err != nil {
						fmt.Fprintf(os.Stderr, "Error updating golangci-lint: %v\n", err)
						continue
					}
					changes = append(changes, "Updated golangci-lint")
				}
			}

			if updateHugo && project.Hugo != nil {
				change, planErr := service.PlanHugo(project)
				if planErr != nil {
					fmt.Fprintf(os.Stderr, "Error updating Hugo: %v\n", planErr)
					continue
				}
				if change.Status != update.StatusUpToDate {
					if err := service.UpdateHugo(project, updateDryRun); err != nil {
						fmt.Fprintf(os.Stderr, "Error updating Hugo: %v\n", err)
						continue
					}
					changes = append(changes, "Updated Hugo")
				}
			}

			if updateSecurity && project.Dependencies != nil && project.Dependencies.Security {
				change, planErr := service.PlanSecurity(project)
				if planErr != nil {
					fmt.Fprintf(os.Stderr, "Error updating dependencies: %v\n", planErr)
					continue
				}
				if change.Status != update.StatusUpToDate {
					if err := service.UpdateSecurity(project, updateDryRun); err != nil {
						fmt.Fprintf(os.Stderr, "Error updating dependencies: %v\n", err)
						continue
					}
					changes = append(changes, "Updated dependencies")
				}
			}

			if updatePackages && project.GoMod != nil {
				checker := update.NewVersionChecker()
				err = checker.UpdatePackages(project.Path, "patch", updateDryRun)
				if err != nil {
					fmt.Fprintf(os.Stderr, "Error updating packages: %v\n", err)
					continue
				}
				changes = append(changes, "Updated Go packages")
			}

			if len(changes) > 0 {
				if updateDryRun {
					fmt.Printf("[DRY RUN] Would create branch and commit: %v\n", changes)
					continue
				}

				branchName, err := service.CreateBranchAndCommit(project, changes)
				if err != nil {
					fmt.Fprintf(os.Stderr, "Error creating branch/commit: %v\n", err)
					continue
				}

				if updatePR {
					if err := service.CreatePRWithBase(project, branchName, changes, updateBase); err != nil {
						fmt.Fprintf(os.Stderr, "Error creating PR: %v\n", err)
						continue
					}
				}

				fmt.Printf("Update completed for %s\n", project.Name)
			}
		}
	},
}

func runDryRunPlan(service *update.UpdateService, list []entities.UpdateProject) {
	changes := make([]update.PlannedChange, 0, len(list))

	for _, project := range list {
		branch := service.CurrentBranch(project)

		if (updateGoMod || updateGoVersion) && project.GoVersion != nil {
			strategy := entities.ParseUpdateStrategy(project.GoVersion.UpdateStrategy.String())
			change, err := service.PlanGoVersion(project, strategy, updateMajor)
			changes = append(changes, dryRunChange(project, branch, "go version", change, err))
		}

		if updateDockerImage && project.DockerImage != nil {
			strategy := entities.ParseUpdateStrategy(project.DockerImage.UpdateStrategy.String())
			change, err := service.PlanDockerImage(project, strategy, updateMajor)
			changes = append(changes, dryRunChange(project, branch, "docker image", change, err))
		}

		if updateGolangciLint && project.GolangciLint != nil {
			change, err := service.PlanGolangciLint(project)
			changes = append(changes, dryRunChange(project, branch, "golangci-lint", change, err))
		}

		if updateHugo && project.Hugo != nil {
			change, err := service.PlanHugo(project)
			changes = append(changes, dryRunChange(project, branch, "hugo", change, err))
		}

		if updateSecurity && project.Dependencies != nil && project.Dependencies.Security {
			change, err := service.PlanSecurity(project)
			changes = append(changes, dryRunChange(project, branch, "dependencies", change, err))
		}
	}

	update.PrintPlan(os.Stdout, changes)

	if updatePackages {
		for _, project := range list {
			if project.GoMod == nil {
				continue
			}

			fmt.Printf("\n--- %s: packages ---\n", project.Name)
			checker := update.NewVersionChecker()
			if err := checker.UpdatePackages(project.Path, "patch", true); err != nil {
				fmt.Fprintf(os.Stderr, "Error updating packages: %v\n", err)
			}
		}
	}
}

func dryRunChange(project entities.UpdateProject, branch, kind string, change update.PlannedChange, err error) update.PlannedChange {
	if err != nil {
		return update.PlannedChange{Project: project.Name, Branch: branch, Kind: kind, Status: "ERROR: " + err.Error()}
	}

	change.Branch = branch
	return change
}

func runListVersions() {
	checker := update.NewVersionChecker()

	if updateGoMod {
		projects, err := update.New().LoadUpdateConfig(updateConfigPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
			os.Exit(1)
		}

		for _, project := range projects {
			if project.GoMod != nil {
				fmt.Printf("\n=== %s: Library updates ===\n", project.Name)
				if err := checker.ListGoLibUpdates(project.Path); err != nil {
					fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				}
			}
		}
	}

	if updateGoVersion {
		if err := checker.ListGoVersions(); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		}
	}

	if updateDockerImage {
		projects, err := update.New().LoadUpdateConfig(updateConfigPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
			os.Exit(1)
		}

		for _, project := range projects {
			if project.DockerImage != nil {
				fmt.Printf("\n=== %s: Docker image updates ===\n", project.Name)
				if err := checker.ListDockerUpdates(project.DockerImage.Base); err != nil {
					fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				}
			}
		}
	}

	if !updateGoMod && !updateGoVersion && !updateDockerImage {
		fmt.Println("Listing all available updates...")
		if err := checker.ListGoVersions(); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		}
	}
}

func confirmDowngrade(project, current, target string) bool {
	fmt.Printf("WARNING: %s would be downgraded from %s to %s.\n", project, current, target)
	fmt.Print("Continue with downgrade? (yes/no): ")

	reader := bufio.NewReader(os.Stdin)
	input, _ := reader.ReadString('\n')
	input = strings.TrimSpace(strings.ToLower(input))

	return input == "yes"
}

func confirmMajorUpdate() bool {
	fmt.Println("WARNING: Major updates may introduce breaking changes.")
	fmt.Print("Are you sure you want to continue? (yes/no): ")

	reader := bufio.NewReader(os.Stdin)
	input, _ := reader.ReadString('\n')
	input = strings.TrimSpace(strings.ToLower(input))

	return input == "yes"
}

func runCreateReportPR() {
	fmt.Println("\n--- Generating Updates Report ---")

	projects, err := update.New().LoadUpdateConfig(updateConfigPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
		return
	}

	checker := update.NewVersionChecker()
	var report strings.Builder

	report.WriteString("# 📦 Dependency Updates Report\n\n")
	fmt.Fprintf(&report, "Generated: %s\n\n", entities.GetTimestampedBranchName())
	report.WriteString("---\n\n")

	for _, project := range projects {
		fmt.Fprintf(&report, "## %s\n\n", project.Name)
		fmt.Fprintf(&report, "Path: `%s`\n\n", project.Path)

		if project.GoMod != nil {
			report.WriteString("### Go Packages\n\n")
			cmd := exec.Command("go", "list", "-m", "-u", "all")
			cmd.Dir = project.Path
			out, err := cmd.CombinedOutput()
			if err != nil {
				report.WriteString("```\nError checking updates\n```\n\n")
			} else {
				hasUpdates := false
				lines := strings.Split(string(out), "\n")
				for _, line := range lines {
					if strings.Contains(line, "->") && !strings.HasPrefix(line, "go:") {
						fmt.Fprintf(&report, "- `%s`\n", line)
						hasUpdates = true
					}
				}
				if !hasUpdates {
					report.WriteString("All packages up to date.\n\n")
				}
			}
		}

		if project.GoVersion != nil {
			report.WriteString("### Go Version\n\n")
			fmt.Fprintf(&report, "Current: %s\n\n", checker.GetCurrentGoVersion(project.Path))
		}

		if project.DockerImage != nil {
			report.WriteString("### Docker Image\n\n")
			fmt.Fprintf(&report, "Current: `%s`\n\n", project.DockerImage.Base)
		}

		report.WriteString("---\n\n")
	}

	report.WriteString("## 🤖 Generated by Whiterose\n\n")
	report.WriteString("Use `whiterose update --packages --config update-config.yaml` to apply updates.\n")

	fmt.Println(report.String())

	if updatePR || updateReport {
		ghToken := os.Getenv("GH_TOKEN")
		if ghToken == "" {
			ghToken = os.Getenv("GITHUB_TOKEN")
		}

		if ghToken == "" {
			fmt.Println("\n⚠️  GH_TOKEN or GITHUB_TOKEN not set. Skipping PR creation.")
			fmt.Println("   Run 'export GH_TOKEN=your_token' to enable PR creation.")
			return
		}

		tmpFile, err := os.CreateTemp("", "whiterose-report-*.md")
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error creating temp file: %v\n", err)
			return
		}
		defer func() { _ = os.Remove(tmpFile.Name()) }()

		if _, err := tmpFile.WriteString(report.String()); err != nil {
			fmt.Fprintf(os.Stderr, "Error writing report: %v\n", err)
			return
		}
		_ = tmpFile.Close()

		branchName := "update/dependency-report-" + strings.ReplaceAll(entities.GetTimestampedBranchName(), " ", "-")

		createPR := exec.Command("gh", "pr", "create",
			"--title", "📦 Dependency Updates Report",
			"--body-file", tmpFile.Name(),
			"--base", updateBase,
			"--head", branchName,
			"--fill",
		)
		createPR.Env = append(os.Environ(), "GH_TOKEN="+ghToken)
		out, err := createPR.CombinedOutput()

		if err != nil {
			fmt.Printf("\n⚠️  Could not create PR automatically: %v\n", err)
			fmt.Println("Report saved to:", tmpFile.Name())
			fmt.Println("\nYou can create the PR manually with:")
			fmt.Printf("   gh pr create --title '📦 Dependency Updates' --body-file %s\n", tmpFile.Name())
		} else {
			fmt.Printf("\n✅ PR created successfully:\n%s\n", string(out))
		}
	}
}

func init() {
	rootCmd.AddCommand(updateCmd)

	updateCmd.Flags().BoolVarP(&updateGoMod, "go-mod", "g", false, "Update/List go.mod dependencies")
	updateCmd.Flags().BoolVarP(&updateGoVersion, "go-version", "v", false, "Update Go version (go.mod + .tool-versions) to the configured target")
	_ = updateCmd.Flags().MarkDeprecated("go-mod", "use --go-version instead")
	updateCmd.Flags().BoolVarP(&updateDockerImage, "docker-image", "d", false, "Update/List Docker base image")
	updateCmd.Flags().BoolVarP(&updatePackages, "packages", "p", false, "Update Go packages to latest versions")
	updateCmd.Flags().BoolVar(&updateGolangciLint, "golangci-lint", false, "Align golangci-lint version in CI workflows to the configured target")
	updateCmd.Flags().BoolVar(&updateHugo, "hugo", false, "Align Hugo version (.tool-versions, Dockerfile, CI) to the configured target")
	updateCmd.Flags().BoolVar(&updateSecurity, "security", false, "Scan dependencies for vulnerabilities (govulncheck) and upgrade fixed modules")
	updateCmd.Flags().BoolVarP(&updateMajor, "major", "m", false, "Update major version (requires confirmation)")
	updateCmd.Flags().BoolVarP(&updateList, "list", "l", false, "List available updates instead of updating")
	updateCmd.Flags().BoolVarP(&updatePR, "pr", "r", false, "Create pull request after pushing (requires gh cli)")
	updateCmd.Flags().BoolVarP(&updateReport, "report", "e", false, "Generate a report with available updates and optionally create PR")
	updateCmd.Flags().BoolVarP(&updateDryRun, "dry-run", "n", false, "Show what would be updated without making changes")
	updateCmd.Flags().BoolVar(&updateNoPush, "no-push", false, "Create the update branch/commit locally without pushing to origin")
	updateCmd.Flags().BoolVar(&updateNoBranch, "no-branch", false, "Commit to the current branch instead of creating a new update branch")
	updateCmd.Flags().BoolVar(&updateAllowDowngrade, "allow-downgrade", false, "Allow downgrading the Go version without confirmation")
	updateCmd.Flags().BoolVar(&updateOffline, "offline", false, "Use only cached Go releases (no network)")
	updateCmd.Flags().BoolVar(&updateRefresh, "refresh-versions", false, "Ignore the Go releases cache and fetch again")
	updateCmd.Flags().StringVarP(&updateConfigPath, "config", "c", "projects.yaml", "Path to projects config file")
	updateCmd.Flags().StringVarP(&updateBase, "base", "b", "main", "Base branch for PR")
}
