package entities

type GitConfig struct {
	Remote string `json:"remote" yaml:"remote"`
	Sync   string `json:"sync" yaml:"sync"`
}

type Project struct {
	Name         string              `json:"name" yaml:"name"`
	Path         string              `json:"path" yaml:"path"`
	Group        string              `json:"group" yaml:"group"`
	Tags         []string            `json:"tags" yaml:"tags"`
	Git          *GitConfig          `json:"git" yaml:"git"`
	GoMod        *GoModConfig        `json:"goMod" yaml:"goMod"`
	GoVersion    *GoVersionConfig    `json:"goVersion" yaml:"goVersion"`
	DockerImage  *DockerImageConfig  `json:"dockerImage" yaml:"dockerImage"`
	GolangciLint *GolangciLintConfig `json:"golangciLint" yaml:"golangciLint"`
	Hugo         *HugoConfig         `json:"hugo" yaml:"hugo"`
	Dependencies *DependenciesConfig `json:"dependencies" yaml:"dependencies"`
}
