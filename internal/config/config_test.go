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
	if len(cfg.Workspaces) != 1 || cfg.Workspaces[0].Path == "" {
		t.Fatalf("unexpected default workspaces: %+v", cfg.Workspaces)
	}
}

func TestDefaultConfigForDirAutoDetectsHugoAndMarkdown(t *testing.T) {
	// Plain directory -> mode: markdown.
	notesDir := t.TempDir()
	mdCfg := DefaultConfigForDir(notesDir)
	if mdCfg.Workspaces[0].Mode != ModeMarkdown {
		t.Errorf("plain dir Mode = %q, want %q", mdCfg.Workspaces[0].Mode, ModeMarkdown)
	}

	// Hugo site with content/blog -> mode: hugo, content/blog, /blog.
	hugoDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(hugoDir, "hugo.toml"), []byte("title = 'Blog'\n"), 0o644); err != nil {
		t.Fatalf("write hugo.toml: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(hugoDir, "content", "blog"), 0o755); err != nil {
		t.Fatalf("mkdir content/blog: %v", err)
	}

	hugoCfg := DefaultConfigForDir(hugoDir)
	ws := hugoCfg.Workspaces[0]
	if ws.Mode != ModeHugo || ws.ContentDir != "content/blog" || ws.URLPrefix != "/blog" {
		t.Errorf("unexpected Hugo auto-detected workspace: %+v", ws)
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
    content_dir: content/articles
    url_prefix: /writing
  - name: journal
    mode: markdown
    path: /tmp/journal
    template: |
      yesterday - 
      today - 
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
	if ws.ContentDir != "content/articles" || ws.URLPrefix != "/writing" {
		t.Errorf("custom content_dir/url_prefix = %q / %q", ws.ContentDir, ws.URLPrefix)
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
	if journal.Template != "yesterday - \ntoday - \n" {
		t.Errorf("journal.Template = %q, want %q", journal.Template, "yesterday - \ntoday - \n")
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
