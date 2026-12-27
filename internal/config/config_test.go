package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissingFileReturnsDefaults(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	cfg, err := Load(missing)
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}

	if cfg.Port != DefaultPort {
		t.Errorf("Port = %d, want %d", cfg.Port, DefaultPort)
	}
	if cfg.DefaultWorkspace != DefaultWorkspaceName {
		t.Errorf("DefaultWorkspace = %q, want %q", cfg.DefaultWorkspace, DefaultWorkspaceName)
	}
	if len(cfg.Workspaces) != 1 || cfg.Workspaces[0].Mode != ModeHugo {
		t.Fatalf("unexpected default workspaces: %+v", cfg.Workspaces)
	}
}

func TestLoadFromYAMLAndResolveWorkspace(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")

	yamlContent := `
default_workspace: blog
port: 4040
workspaces:
  - name: blog
    mode: hugo
    path: ~/desktop/personal-website
  - name: journal
    mode: markdown
    path: /tmp/journal
`
	if err := os.WriteFile(cfgPath, []byte(yamlContent), 0o644); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if cfg.Port != 4040 {
		t.Errorf("Port = %d, want 4040", cfg.Port)
	}

	ws, err := cfg.ResolveWorkspace("", "", "")
	if err != nil {
		t.Fatalf("ResolveWorkspace default error: %v", err)
	}
	if ws.Name != "blog" || ws.Mode != ModeHugo {
		t.Errorf("unexpected default workspace: %+v", ws)
	}
	if ws.Path == "~/desktop/personal-website" {
		t.Errorf("expected ~ to be expanded in workspace path, got %q", ws.Path)
	}

	journal, err := cfg.ResolveWorkspace("journal", "", "")
	if err != nil {
		t.Fatalf("ResolveWorkspace(journal) error: %v", err)
	}
	if journal.Mode != ModeMarkdown || journal.Path != "/tmp/journal" {
		t.Errorf("unexpected journal workspace: %+v", journal)
	}

	override, err := cfg.ResolveWorkspace("journal", "/tmp/custom-site", "")
	if err != nil {
		t.Fatalf("ResolveWorkspace(siteOverride) error: %v", err)
	}
	if override.Path != "/tmp/custom-site" || override.Mode != ModeHugo {
		t.Errorf("unexpected override workspace: %+v", override)
	}

	mdOverride, err := cfg.ResolveWorkspace("", "/tmp/notes", ModeMarkdown)
	if err != nil {
		t.Fatalf("ResolveWorkspace(markdown override) error: %v", err)
	}
	if mdOverride.Path != "/tmp/notes" || mdOverride.Mode != ModeMarkdown {
		t.Errorf("unexpected markdown override workspace: %+v", mdOverride)
	}

	if _, err := cfg.ResolveWorkspace("nonexistent", "", ""); err == nil {
		t.Errorf("expected error for unknown workspace name")
	}
}
