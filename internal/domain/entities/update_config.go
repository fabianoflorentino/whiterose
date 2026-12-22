package entities

import (
	"fmt"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type UpdateStrategy string

const (
	StrategyPatch UpdateStrategy = "patch"
	StrategyMinor UpdateStrategy = "minor"
	StrategyMajor UpdateStrategy = "major"
)

type GoModConfig struct {
	UpdateStrategy UpdateStrategy `json:"updateStrategy" yaml:"updateStrategy"`
}

type DockerImageConfig struct {
	Base           string         `json:"base" yaml:"base"`
	UpdateStrategy UpdateStrategy `json:"updateStrategy" yaml:"updateStrategy"`
	Images         []string       `json:"images" yaml:"images"`
}

type GolangciLintConfig struct {
	Version string `json:"version" yaml:"version"`
}

type HugoConfig struct {
	Version string `json:"version" yaml:"version"`
}

type DependenciesConfig struct {
	Security bool `json:"security" yaml:"security"`
}

type GoVersionConfig struct {
	Version        string         `json:"version" yaml:"version"`
	Target         string         `json:"target" yaml:"target"`
	Verify         string         `json:"verify" yaml:"verify"`
	OnNotReleased  string         `json:"onNotReleased" yaml:"onNotReleased"`
	CacheTTL       string         `json:"cacheTTL" yaml:"cacheTTL"`
	UpdateStrategy UpdateStrategy `json:"updateStrategy" yaml:"updateStrategy"`
}

// DesiredTarget returns the configured target, accepting the legacy version field.
func (c *GoVersionConfig) DesiredTarget() string {
	if c == nil {
		return ""
	}
	if c.Target != "" {
		return c.Target
	}
	return c.Version
}

// VerifyMode returns online, offline or none (defaults to online).
func (c *GoVersionConfig) VerifyMode() string {
	if c == nil || c.Verify == "" {
		return VerifyOnline
	}
	return strings.ToLower(c.Verify)
}

// NotFoundPolicy returns what to do when the target is not a released version.
func (c *GoVersionConfig) NotFoundPolicy() string {
	if c == nil || c.OnNotReleased == "" {
		return NotReleasedSkip
	}
	return strings.ToLower(c.OnNotReleased)
}

// CacheTTLDuration parses cacheTTL, defaulting to 24h.
func (c *GoVersionConfig) CacheTTLDuration() time.Duration {
	if c == nil || c.CacheTTL == "" {
		return 24 * time.Hour
	}
	d, err := time.ParseDuration(c.CacheTTL)
	if err != nil || d < 0 {
		return 24 * time.Hour
	}
	return d
}

const (
	VerifyOnline  = "online"
	VerifyOffline = "offline"
	VerifyNone    = "none"

	NotReleasedSkip  = "skip"
	NotReleasedError = "error"
	NotReleasedClamp = "clamp"
)

// UpdateProject is kept as an alias for backwards compatibility. A project is
// the unit managed by every command that reads the projects config.
type UpdateProject = Project

type UpdateConfig struct {
	Projects []UpdateProject `json:"projects" yaml:"projects"`
}

func ParseUpdateConfig(data []byte) ([]UpdateProject, error) {
	config := UpdateConfig{}
	if err := unmarshalYAML(data, &config); err != nil {
		return nil, fmt.Errorf("failed to parse config: %w", err)
	}
	return config.Projects, nil
}

func unmarshalYAML(data []byte, v interface{}) error {
	return yaml.Unmarshal(data, v)
}

func GetTimestampedBranchName() string {
	ts := time.Now().Format("20060102-150405")
	return fmt.Sprintf("update-%s", ts)
}

func (s UpdateStrategy) String() string {
	return string(s)
}

func ParseUpdateStrategy(s string) UpdateStrategy {
	switch strings.ToLower(s) {
	case "major":
		return StrategyMajor
	case "minor":
		return StrategyMinor
	default:
		return StrategyPatch
	}
}
