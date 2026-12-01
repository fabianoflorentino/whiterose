// Package projects loads and inspects the set of projects managed by whiterose.
package projects

import (
	"errors"
	"fmt"
	"os"

	"github.com/fabianoflorentino/whiterose/internal/domain/entities"
)

// DefaultConfigPath is where project management commands look for their config.
const DefaultConfigPath = "projects.yaml"

// ExampleConfig is shown when no project configuration is available.
const ExampleConfig = `projects:
  - name: my-project
    path: /absolute/path/to/my-project
    goMod:
      updateStrategy: minor
    goVersion:
      updateStrategy: minor
    dockerImage:
      base: golang:1.27-alpine
      updateStrategy: minor
`

var (
	ErrConfigNotFound = errors.New("projects config not found")
	ErrNoProjects     = errors.New("no projects configured")
)

// Load reads the projects config file (YAML or JSON) and returns its projects.
// It fails when the file is missing or has no projects, so commands never run
// against an implicit/empty configuration.
func Load(path string) ([]entities.Project, error) {
	if path == "" {
		return nil, fmt.Errorf("%w: no config path given\n\nPass -c/--config or create %q, for example:\n\n%s",
			ErrConfigNotFound, DefaultConfigPath, ExampleConfig)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%w: %q: %v\n\nCreate it (or pass -c/--config) with at least one project, for example:\n\n%s",
			ErrConfigNotFound, path, err, ExampleConfig)
	}

	loaded, err := entities.ParseUpdateConfig(data)
	if err != nil {
		return nil, err
	}

	if len(loaded) == 0 {
		return nil, fmt.Errorf("%w: %q\n\nAdd at least one project, for example:\n\n%s",
			ErrNoProjects, path, ExampleConfig)
	}

	return loaded, nil
}
