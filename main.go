package main

import (
	"log"

	"github.com/fabianoflorentino/whiterose/cmd"
	"github.com/fabianoflorentino/whiterose/config"
)

func main() {
	cfg := config.LoadOrDefault()
	if config.HasConfigFile() {
		log.Printf("Using config: git.base=%s, repo.path=%s", cfg.Git.Base, cfg.Repo.Path)
	} else {
		log.Printf("Warning: no whiterose config found (looked for ~/.config/whiterose.yaml and ./whiterose.yaml); using built-in values")
	}

	if err := cmd.Execute(); err != nil {
		log.Fatalf("Failed to execute command: %v", err)
	}
}
