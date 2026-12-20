package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveLoadClearPermissions(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)

	want := &Credentials{
		APIKey:     "sk-test-123",
		MaskedKey:  "sk-…123",
		BaseURL:    "https://mobytok.vn/",
		APIBase:    "https://mobytok.vn/",
		OpenAIBase: "https://mobytok.vn/v1/",
	}
	if err := Save(want); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	p := filepath.Join(dir, "mobytok", "credentials.json")
	info, err := os.Stat(p)
	if err != nil {
		t.Fatalf("Stat failed: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected 0600 permissions, got %o", perm)
	}

	got, err := Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if got.APIKey != want.APIKey || got.APIBase != "https://mobytok.vn" || got.OpenAIBase != "https://mobytok.vn/v1" {
		t.Fatalf("unexpected loaded credentials: %+v", got)
	}
	if len(got.Models) == 0 {
		t.Fatalf("expected default models to be populated")
	}

	if err := Clear(); err != nil {
		t.Fatalf("Clear failed: %v", err)
	}
	if _, err := Load(); err == nil {
		t.Fatalf("expected error after Clear")
	}
}
