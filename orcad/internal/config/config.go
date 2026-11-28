// Package config loads and saves orcad settings.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type Settings struct {
	VaultPath        string            `json:"vault_path"`
	SessionsDir      string            `json:"sessions_dir"`
	ProjectsDir      string            `json:"projects_dir"`
	ReposRoot        string            `json:"repos_root"`
	ProjectFolders   map[string]string `json:"project_folders"`
	OllamaURL        string            `json:"ollama_url"`
	OllamaModel      string            `json:"ollama_model"`
	LLMBackend       string            `json:"llm_backend"` // "ollama" or "claude" (Claude Code subscription, Haiku)
	DefaultMode      string            `json:"default_mode"` // "ask" or "auto"
	SkipModePicker   bool              `json:"skip_mode_picker"`
	AutoAllowedTools []string          `json:"auto_allowed_tools"`
	GitSync          bool              `json:"git_sync"`
	ClaudePath       string            `json:"claude_path"`
}

func defaults() Settings {
	return Settings{
		VaultPath:        `C:\Users\andre\GitHub\Odin`,
		SessionsDir:      "20_Memory/Sessions",
		ProjectsDir:      "10_Projects",
		ReposRoot:        `C:\Users\andre\GitHub`,
		ProjectFolders:   map[string]string{},
		OllamaURL:        "http://100.93.71.27:11434",
		OllamaModel:      "gemma4:e4b",
		LLMBackend:       "claude",
		DefaultMode:      "ask",
		AutoAllowedTools: []string{"Read", "Grep", "Glob"},
		GitSync:          true,
		ClaudePath:       "claude",
	}
}

// Dir returns the Orca config directory, creating it if missing.
func Dir() (string, error) {
	if d := os.Getenv("ORCA_CONFIG_DIR"); d != "" { // hidden override for manual testing
		return d, os.MkdirAll(d, 0o755)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	d := filepath.Join(base, "Orca")
	return d, os.MkdirAll(d, 0o755)
}

// Load reads settings.json from dir; if missing it writes and returns defaults.
func Load(dir string) (Settings, error) {
	s := defaults()
	b, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if errors.Is(err, os.ErrNotExist) {
		return s, Save(dir, s)
	}
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(b, &s)
}

func Save(dir string, s Settings) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "settings.json"), b, 0o644)
}

// RepoFor resolves a project name to a repo path.
func (s Settings) RepoFor(project string) (string, bool) {
	if p, ok := s.ProjectFolders[project]; ok && p != "" {
		return p, true
	}
	p := filepath.Join(s.ReposRoot, project)
	if fi, err := os.Stat(p); err == nil && fi.IsDir() {
		return p, true
	}
	return "", false
}
