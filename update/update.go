package update

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/fabianoflorentino/whiterose/internal/domain/entities"
	"github.com/fabianoflorentino/whiterose/projects"
)

type UpdateService struct {
	prBase     string
	executor   CommandExecutor
	httpClient HTTPClient
	push       bool
	noBranch   bool
	releases   ReleaseSource
}

func New() *UpdateService {
	return &UpdateService{
		prBase:     "main",
		push:       true,
		executor:   &RealCommandExecutor{},
		httpClient: &RealHTTPClient{},
		releases:   defaultReleaseSource(),
	}
}

// SetHTTPClient overrides the HTTP client used to query image registries.
func (s *UpdateService) SetHTTPClient(client HTTPClient) {
	s.httpClient = client
}

// SetReleaseSource overrides where released Go versions come from.
func (s *UpdateService) SetReleaseSource(source ReleaseSource) {
	s.releases = source
}

// ConfigureReleases selects the online or offline release source.
func (s *UpdateService) ConfigureReleases(offline, refresh bool) {
	if offline {
		path, err := releaseCachePath()
		if err != nil {
			s.releases = &OfflineReleaseSource{}
			return
		}
		s.releases = NewOfflineReleaseSource(path)
		return
	}

	source := defaultReleaseSource()
	if cached, ok := source.(*CachedReleaseSource); ok {
		cached.SetRefresh(refresh)
	}
	s.releases = source
}

type CommandExecutor interface {
	Run(cmd string, args ...string) (string, error)
}

type RealCommandExecutor struct{}

func (e *RealCommandExecutor) Run(cmd string, args ...string) (string, error) {
	c := exec.Command(cmd, args...)
	out, err := c.CombinedOutput()
	return string(out), err
}

func (s *UpdateService) SetPRBase(base string) {
	s.prBase = base
}

// SetPush controls whether update branches are pushed to origin.
func (s *UpdateService) SetPush(push bool) {
	s.push = push
}

// SetNoBranch controls whether updates are committed to the current branch
// instead of creating a new one.
func (s *UpdateService) SetNoBranch(noBranch bool) {
	s.noBranch = noBranch
}

func (s *UpdateService) UpdateGoMod(project entities.UpdateProject, strategy entities.UpdateStrategy, major, dryRun bool) error {
	change, err := s.PlanGoMod(project, strategy, major)
	if err != nil {
		return err
	}

	if dryRun {
		fmt.Printf("[DRY RUN] Would update go.mod in %s: %s -> %s\n", project.Name, change.Current, change.Target)
		return nil
	}

	goModPath := filepath.Join(project.Path, "go.mod")
	if err := s.updateGoModFile(goModPath, change.Target); err != nil {
		return fmt.Errorf("failed to update go.mod: %w", err)
	}

	if err := s.runGoModTidy(project.Path); err != nil {
		return fmt.Errorf("failed to run go mod tidy: %w", err)
	}

	fmt.Printf("Updated go.mod in %s: %s -> %s\n", project.Name, change.Current, change.Target)
	return nil
}

func (s *UpdateService) UpdateGoVersion(project entities.UpdateProject, strategy entities.UpdateStrategy, major, dryRun bool) error {
	change, err := s.PlanGoVersion(project, strategy, major)
	if err != nil {
		return err
	}

	if dryRun {
		fmt.Printf("[DRY RUN] Would update Go version in %s: %s -> %s\n", project.Name, change.Current, change.Target)
		return nil
	}

	goModPath := filepath.Join(project.Path, "go.mod")
	if err := s.updateGoModFile(goModPath, change.Target); err != nil {
		return fmt.Errorf("failed to update Go version in go.mod: %w", err)
	}

	if _, err := setToolVersionsGoVersion(project.Path, change.Target); err != nil {
		return fmt.Errorf("failed to update .tool-versions: %w", err)
	}

	if err := s.runGoModTidy(project.Path); err != nil {
		return fmt.Errorf("failed to run go mod tidy: %w", err)
	}

	fmt.Printf("Updated Go version in %s: %s -> %s\n", project.Name, change.Current, change.Target)
	return nil
}

func (s *UpdateService) UpdateDockerImage(project entities.UpdateProject, strategy entities.UpdateStrategy, major, dryRun bool) error {
	dockerfilePath := filepath.Join(project.Path, "Dockerfile")
	content, err := os.ReadFile(dockerfilePath)
	if err != nil {
		return fmt.Errorf("failed to read Dockerfile: %w", err)
	}

	if project.DockerImage != nil && len(project.DockerImage.Images) > 0 {
		return s.updateDockerImages(project, string(content), dryRun)
	}

	change, err := s.PlanDockerImage(project, strategy, major)
	if err != nil {
		return err
	}

	if dryRun {
		fmt.Printf("[DRY RUN] Would update Docker image in %s: %s -> %s\n", project.Name, change.Current, change.Target)
		return nil
	}

	newContent := strings.Replace(string(content), change.Current, change.Target, 1)
	if err := os.WriteFile(dockerfilePath, []byte(newContent), 0644); err != nil {
		return fmt.Errorf("failed to write Dockerfile: %w", err)
	}

	fmt.Printf("Updated Docker image in %s: %s -> %s\n", project.Name, change.Current, change.Target)
	return nil
}

func (s *UpdateService) updateDockerImages(project entities.UpdateProject, content string, dryRun bool) error {
	change, err := planDockerImages(project, content)
	if err != nil {
		return err
	}

	if dryRun {
		fmt.Printf("[DRY RUN] Would update Docker images in %s: %s -> %s\n", project.Name, change.Current, change.Target)
		return nil
	}

	if change.Status == StatusUpToDate {
		return nil
	}

	newContent, _ := setDockerImageTags(content, project.DockerImage.Images)
	if err := os.WriteFile(filepath.Join(project.Path, "Dockerfile"), []byte(newContent), 0644); err != nil {
		return fmt.Errorf("failed to write Dockerfile: %w", err)
	}

	fmt.Printf("Updated Docker images in %s: %s -> %s\n", project.Name, change.Current, change.Target)
	return nil
}

func (s *UpdateService) CreateBranchAndCommit(project entities.UpdateProject, changes []string) (string, error) {
	projectPath := project.Path

	origDir, _ := os.Getwd()
	defer func() { _ = os.Chdir(origDir) }()

	if err := os.Chdir(projectPath); err != nil {
		return "", fmt.Errorf("failed to change to project directory: %w", err)
	}

	branchName := "update/" + entities.GetTimestampedBranchName()
	if s.noBranch {
		out, err := exec.Command("git", "rev-parse", "--abbrev-ref", "HEAD").Output()
		if err != nil {
			return "", fmt.Errorf("failed to get current branch: %w", err)
		}
		branchName = strings.TrimSpace(string(out))
	} else {
		cmd := exec.Command("git", "checkout", "-b", branchName)
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", fmt.Errorf("failed to create branch %s: %w\n%s", branchName, err, out)
		}
	}

	for _, file := range []string{"go.mod", "go.sum", "Dockerfile", ".tool-versions", ".github/workflows"} {
		if _, err := os.Stat(filepath.Join(projectPath, file)); err != nil {
			continue
		}

		cmd := exec.Command("git", "add", "--", file)
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", fmt.Errorf("git add %s failed: %w\n%s", file, err, out)
		}
	}

	commitMsg := "chore: update dependencies\n\n" + strings.Join(changes, "\n")
	cmd := exec.Command("git", "commit", "-m", commitMsg)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("git commit failed: %w\n%s", err, out)
	}

	if s.noBranch {
		fmt.Printf("Committed to branch %s\n", branchName)
	} else {
		fmt.Printf("Created branch %s with commit\n", branchName)
	}

	if !s.push {
		fmt.Println("Skipped push (--no-push)")
		return branchName, nil
	}

	cmd = exec.Command("git", "push", "origin", branchName)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("git push failed: %w\n%s", err, out)
	}

	fmt.Printf("Pushed branch %s to origin\n", branchName)
	return branchName, nil
}

func (s *UpdateService) CreatePR(project entities.UpdateProject, branchName string, changes []string) error {
	return s.CreatePRWithBase(project, branchName, changes, s.prBase)
}

func (s *UpdateService) CreatePRWithBase(project entities.UpdateProject, branchName string, changes []string, base string) error {
	cmd := exec.Command("gh", "pr", "create",
		"--title", fmt.Sprintf("chore: update dependencies in %s", project.Name),
		"--body", fmt.Sprintf("## Summary\n- %s\n\nAuto-generated by whiterose update command.", strings.Join(changes, "\n- ")),
		"--head", branchName,
		"--base", base,
	)
	cmd.Dir = project.Path

	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to create PR: %w\n%s", err, out)
	}

	fmt.Printf("PR created: %s\n", strings.TrimSpace(string(out)))
	return nil
}

func (s *UpdateService) LoadUpdateConfig(configPath string) ([]entities.UpdateProject, error) {
	return projects.Load(configPath)
}

// CurrentBranch returns the branch currently checked out in the project.
func (s *UpdateService) CurrentBranch(project entities.UpdateProject) string {
	cmd := exec.Command("git", "-C", project.Path, "rev-parse", "--abbrev-ref", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// DirtyTargetFiles returns the update-managed files (go.mod, go.sum, Dockerfile)
// that already have uncommitted changes, so callers can avoid mixing them into
// an update commit.
func (s *UpdateService) DirtyTargetFiles(project entities.UpdateProject) ([]string, error) {
	cmd := exec.Command("git", "-C", project.Path, "status", "--porcelain", "--", "go.mod", "go.sum", "Dockerfile", ".tool-versions")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}

	var files []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line != "" {
			files = append(files, strings.TrimSpace(line))
		}
	}

	return files, nil
}

func (s *UpdateService) getCurrentGoVersion(goModPath string) string {
	content, _ := os.ReadFile(goModPath)
	lines := strings.Split(string(content), "\n")
	for _, line := range lines {
		if strings.HasPrefix(line, "go ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "go "))
		}
	}
	return ""
}

func (s *UpdateService) calculateNewVersion(current string, strategy entities.UpdateStrategy, major bool) string {
	if current == "" {
		return "1.25.0"
	}

	parts := strings.Split(current, ".")
	if len(parts) < 2 {
		return current
	}

	majorNum, err := strconv.Atoi(parts[0])
	if err != nil {
		return current
	}

	minorNum, err := strconv.Atoi(parts[1])
	if err != nil {
		return current
	}

	patchNum := 0
	if len(parts) >= 3 {
		if patch, err := strconv.Atoi(parts[2]); err == nil {
			patchNum = patch
		}
	}

	if major {
		majorNum++
		minorNum = 0
		patchNum = 0
	} else if strategy == entities.StrategyMajor {
		majorNum++
		minorNum = 0
		patchNum = 0
	} else if strategy == entities.StrategyMinor {
		minorNum++
		patchNum = 0
	} else {
		patchNum++
	}

	goVersion := fmt.Sprintf("%d.%d.%d", majorNum, minorNum, patchNum)
	if major || strategy == entities.StrategyMajor {
		goVersion += "-rc.1"
	}
	return goVersion
}

func (s *UpdateService) extractDockerImage(dockerfile string) string {
	lines := strings.Split(dockerfile, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "FROM ") {
			fields := strings.Fields(line)
			for _, field := range fields[1:] {
				if strings.HasPrefix(field, "--") {
					continue
				}
				return field
			}
		}
	}
	return ""
}

func (s *UpdateService) calculateNewDockerImage(current string, strategy entities.UpdateStrategy, major bool) string {
	parts := strings.Split(current, ":")
	if len(parts) != 2 {
		return current
	}

	image := parts[0]
	version := parts[1]

	versionParts := strings.Split(version, "-")
	baseVersion := versionParts[0]

	numParts := strings.Split(baseVersion, ".")
	if len(numParts) < 2 {
		return current
	}

	majorNum := 0
	minorNum := 0
	if _, err := fmt.Sscanf(baseVersion, "%d.%d", &majorNum, &minorNum); err != nil {
		return current
	}

	if major {
		majorNum++
		minorNum = 0
	} else if strategy == entities.StrategyMajor {
		majorNum++
		minorNum = 0
	} else if strategy == entities.StrategyMinor {
		minorNum++
	}

	newVersion := fmt.Sprintf("%d.%d", majorNum, minorNum)
	if len(versionParts) > 1 {
		newVersion += "-" + versionParts[1]
	}

	return image + ":" + newVersion
}

// concreteGoTarget returns the configured Go version when it is a literal
// version (not a latest-* keyword), normalized without the "go" prefix.
func concreteGoTarget(project entities.UpdateProject) string {
	if project.GoVersion == nil {
		return ""
	}

	desired := strings.ToLower(strings.TrimSpace(project.GoVersion.DesiredTarget()))
	switch desired {
	case "", "latest-stable", "stable", "latest-patch", "latest", "next-minor":
		return ""
	}

	if _, _, ok := parseMajorMinor(desired); !ok {
		return ""
	}

	return normalizeGoVersion(desired)
}

// deriveDockerTag rebuilds a golang base image tag using the target Go version
// while preserving the tag suffix (e.g. golang:1.27-alpine -> golang:1.27.5-alpine).
// It returns "" when the image is not golang or the tag has no version prefix.
func deriveDockerTag(current, goVersion string) string {
	return deriveImageTag(current, "golang", goVersion)
}

func (s *UpdateService) updateGoModFile(path string, version string) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	lines := strings.Split(string(content), "\n")
	newLines := make([]string, 0)
	for _, line := range lines {
		if strings.HasPrefix(line, "go ") {
			newLines = append(newLines, "go "+version)
		} else {
			newLines = append(newLines, line)
		}
	}

	return os.WriteFile(path, []byte(strings.Join(newLines, "\n")), 0644)
}

// runInDir runs a command in the given directory and returns its output.
func (s *UpdateService) runInDir(dir, cmd string, args ...string) (string, error) {
	origDir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Chdir(origDir) }()

	if err := os.Chdir(dir); err != nil {
		return "", err
	}

	return s.executor.Run(cmd, args...)
}

func (s *UpdateService) runGoModTidy(projectPath string) error {
	out, err := s.runInDir(projectPath, "go", "mod", "tidy")
	if err != nil {
		return fmt.Errorf("%w: %s", err, out)
	}
	return nil
}
