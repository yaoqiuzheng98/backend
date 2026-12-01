package config

import (
	"os"
	"path/filepath"
	"testing"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func TestLoadAppliesDefaults(t *testing.T) {
	path := writeConfig(t, "[server]\naddr = \":9090\"\n")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Server.BasePath != "/api" {
		t.Fatalf("base_path = %q, want /api", cfg.Server.BasePath)
	}
	if cfg.Mongo.Database != "xhs_pool" {
		t.Fatalf("database = %q, want xhs_pool", cfg.Mongo.Database)
	}
	if cfg.Session.TTLHours != 720 {
		t.Fatalf("ttl_hours = %d, want 720", cfg.Session.TTLHours)
	}
	if cfg.Redbook.TimeoutSeconds != 15 {
		t.Fatalf("timeout_seconds = %d, want 15", cfg.Redbook.TimeoutSeconds)
	}
	if cfg.DeepSeek.Thinking != "disabled" {
		t.Fatalf("thinking = %q, want disabled", cfg.DeepSeek.Thinking)
	}
	if cfg.DeepSeek.ReasoningEffort != "low" {
		t.Fatalf("reasoning_effort = %q, want low", cfg.DeepSeek.ReasoningEffort)
	}
}

func TestLoadRejectsBadBasePath(t *testing.T) {
	path := writeConfig(t, "[server]\nbase_path = \"api\"\n")

	if _, err := Load(path); err == nil {
		t.Fatal("expected error for base_path without leading slash")
	}
}

func TestLoadRejectsBadDeepSeekThinking(t *testing.T) {
	path := writeConfig(t, "[deepseek]\nthinking = \"auto\"\n")

	if _, err := Load(path); err == nil {
		t.Fatal("expected error for invalid thinking")
	}
}
