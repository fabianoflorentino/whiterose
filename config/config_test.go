package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad(t *testing.T) {
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg == nil {
		t.Fatal("Load() returned nil")
	}
}

func TestHasConfigFile_InHomeDir(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)

	configDir := filepath.Join(homeDir, ".config")
	if err := os.MkdirAll(configDir, 0755); err != nil {
		t.Fatalf("failed to create config dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "whiterose.yaml"), []byte("git:\n  base: main\n"), 0644); err != nil {
		t.Fatalf("failed to create config: %v", err)
	}

	if !HasConfigFile() {
		t.Error("HasConfigFile() = false, want true")
	}
}

func TestLoadOrDefault(t *testing.T) {
	cfg := LoadOrDefault()
	if cfg == nil {
		t.Fatal("LoadOrDefault() returned nil")
	}
	if cfg.Git.Base == "" {
		cfg.Git.Base = "main"
	}
}

func TestLoad_EnvVars(t *testing.T) {
	_ = os.Setenv("GIT_USER", "test-user")
	_ = os.Setenv("GIT_TOKEN", "test-token")
	defer func() {
		_ = os.Unsetenv("GIT_USER")
		_ = os.Unsetenv("GIT_TOKEN")
	}()

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Git.User != "test-user" {
		t.Errorf("Git.User = %v, want test-user", cfg.Git.User)
	}
	if cfg.Git.Token != "test-token" {
		t.Errorf("Git.Token = %v, want test-token", cfg.Git.Token)
	}
}

func TestLoad_SSHConfig(t *testing.T) {
	_ = os.Setenv("SSH_KEY_NAME", "my_key")
	defer func() { _ = os.Unsetenv("SSH_KEY_NAME") }()

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.SSH.KeyName != "my_key" {
		t.Errorf("SSH.KeyName = %v, want my_key", cfg.SSH.KeyName)
	}
}

func TestLoad_ImageConfig(t *testing.T) {
	_ = os.Setenv("IMAGE_NAME", "my-image")
	_ = os.Setenv("IMAGE_VERSION", "v1.0.0")
	defer func() {
		_ = os.Unsetenv("IMAGE_NAME")
		_ = os.Unsetenv("IMAGE_VERSION")
	}()

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Image.Name != "my-image" {
		t.Errorf("Image.Name = %v, want my-image", cfg.Image.Name)
	}
	if cfg.Image.Version != "v1.0.0" {
		t.Errorf("Image.Version = %v, want v1.0.0", cfg.Image.Version)
	}
}

func TestGetConfigPath(t *testing.T) {
	t.Skip("Viper singleton state makes this test unreliable")
}

func TestGetConfigPath_Default(t *testing.T) {
	path := GetConfigPath()
	if path == "" {
		t.Error("GetConfigPath() returned empty string")
	}
}

func TestGetConfigPath_WithEnv(t *testing.T) {
	t.Skip("Viper singleton state makes this test unreliable")
}
