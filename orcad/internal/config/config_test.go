package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissingWritesDefaults(t *testing.T) {
	dir := t.TempDir()
	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.DefaultMode != "ask" || !s.GitSync {
		t.Fatalf("bad defaults: %+v", s)
	}
	if _, err := os.Stat(filepath.Join(dir, "settings.json")); err != nil {
		t.Fatal("settings.json not written")
	}
}

func TestLoadPartialKeepsDefaults(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"ollama_model":"x","bogus":1}`), 0o644)
	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.OllamaModel != "x" || s.SessionsDir != "20_Memory/Sessions" {
		t.Fatalf("bad merge: %+v", s)
	}
}

func TestRepoFor(t *testing.T) {
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "Foo"), 0o755)
	s := Settings{ReposRoot: root, ProjectFolders: map[string]string{"Bar": "/x/bar"}}
	if p, ok := s.RepoFor("Bar"); !ok || p != "/x/bar" {
		t.Fatalf("mapping: %q %v", p, ok)
	}
	if p, ok := s.RepoFor("Foo"); !ok || p != filepath.Join(root, "Foo") {
		t.Fatalf("root: %q %v", p, ok)
	}
	if _, ok := s.RepoFor("Nope"); ok {
		t.Fatal("expected !ok")
	}
}
