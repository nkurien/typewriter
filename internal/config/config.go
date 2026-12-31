package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	DefaultPort          = 3030
	DefaultWorkspaceName = "blog"
	DefaultContentDir    = "content/posts"
	DefaultURLPrefix     = "/posts"
	ModeHugo             = "hugo"
	ModeMarkdown         = "markdown"
)

// WorkspaceConfig describes a configured writing workspace.
type WorkspaceConfig struct {
	Name       string `yaml:"name"`
	Mode       string `yaml:"mode"`
	Path       string `yaml:"path"`
	ContentDir string `yaml:"content_dir,omitempty"`
	URLPrefix  string `yaml:"url_prefix,omitempty"`
	Template   string `yaml:"template,omitempty"`
}

// Config is the top-level ~/.config/typewriter/config.yaml schema.
type Config struct {
	DefaultWorkspace string            `yaml:"default_workspace"`
	Port             int               `yaml:"port"`
	Workspaces       []WorkspaceConfig `yaml:"workspaces"`
}

// DefaultPath returns ~/.config/typewriter/config.yaml.
func DefaultPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".config", "typewriter", "config.yaml"), nil
}

// DefaultConfig returns a zero-config default pointing at the current working
// directory, auto-detecting Hugo vs plain Markdown mode.
func DefaultConfig() Config {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	return DefaultConfigForDir(cwd)
}

// DefaultConfigForDir inspects dir and configures either a Hugo workspace
// (when a Hugo config file is found) or a plain Markdown workspace.
func DefaultConfigForDir(dir string) Config {
	name := filepath.Base(dir)
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = DefaultWorkspaceName
	}

	ws := WorkspaceConfig{
		Name: name,
		Mode: ModeMarkdown,
		Path: dir,
	}

	if IsHugoSite(dir) {
		ws.Mode = ModeHugo
		ws.ContentDir, ws.URLPrefix = DetectHugoContentSection(dir)
	}

	return Config{
		DefaultWorkspace: ws.Name,
		Port:             DefaultPort,
		Workspaces:       []WorkspaceConfig{ws},
	}
}

// IsHugoSite reports whether dir contains a Hugo configuration file or directory.
func IsHugoSite(dir string) bool {
	candidates := []string{
		"hugo.toml", "hugo.yaml", "hugo.yml", "hugo.json",
		"config.toml", "config.yaml", "config.yml", "config.json",
		filepath.Join("config", "_default"),
	}
	for _, rel := range candidates {
		if _, err := os.Stat(filepath.Join(dir, rel)); err == nil {
			return true
		}
	}
	return false
}

// DetectHugoContentSection chooses a sensible default content directory and URL
// prefix for a Hugo site, falling back to content/posts and /posts.
func DetectHugoContentSection(siteDir string) (contentDir, urlPrefix string) {
	sections := []string{"posts", "blog", "post", "articles"}
	for _, sec := range sections {
		candidate := filepath.Join(siteDir, "content", sec)
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return filepath.ToSlash(filepath.Join("content", sec)), "/" + sec
		}
	}
	return DefaultContentDir, DefaultURLPrefix
}

// Load reads config from path (or DefaultPath if empty).
// A missing file is not an error. DefaultConfig is returned instead.
func Load(path string) (Config, error) {
	if path == "" {
		var err error
		path, err = DefaultPath()
		if err != nil {
			return DefaultConfig(), nil
		}
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DefaultConfig(), nil
		}
		return Config{}, fmt.Errorf("read config %q: %w", path, err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config %q: %w", path, err)
	}

	return applyDefaults(cfg), nil
}

// ResolveWorkspace selects the active workspace, honouring an explicit --site
// path override (and optional --mode) ahead of a named workspace lookup.
func (c Config) ResolveWorkspace(name, siteOverride, modeOverride string) (WorkspaceConfig, error) {
	if siteOverride != "" {
		expanded := expandHome(siteOverride)
		mode := modeOverride
		if mode == "" {
			mode = ModeHugo
		}
		ws := WorkspaceConfig{
			Name: filepath.Base(expanded),
			Mode: mode,
			Path: expanded,
		}
		if ws.Name == "" || ws.Name == "." || ws.Name == string(filepath.Separator) {
			ws.Name = "site"
		}
		return normaliseWorkspace(ws), nil
	}

	target := name
	if target == "" {
		target = c.DefaultWorkspace
	}

	for _, ws := range c.Workspaces {
		if ws.Name == target {
			return normaliseWorkspace(ws), nil
		}
	}

	return WorkspaceConfig{}, fmt.Errorf("workspace %q not found in config", target)
}

func applyDefaults(cfg Config) Config {
	defaults := DefaultConfig()
	if cfg.Port <= 0 {
		cfg.Port = defaults.Port
	}
	if len(cfg.Workspaces) == 0 {
		cfg.Workspaces = defaults.Workspaces
	}
	for i := range cfg.Workspaces {
		cfg.Workspaces[i] = normaliseWorkspace(cfg.Workspaces[i])
	}
	if cfg.DefaultWorkspace == "" {
		cfg.DefaultWorkspace = cfg.Workspaces[0].Name
	}
	return cfg
}

func normaliseWorkspace(ws WorkspaceConfig) WorkspaceConfig {
	if ws.Mode == "" {
		ws.Mode = ModeHugo
	}
	ws.Path = expandHome(ws.Path)
	if ws.Mode == ModeHugo {
		if ws.ContentDir == "" {
			ws.ContentDir, _ = DetectHugoContentSection(ws.Path)
		}
		ws.ContentDir = filepath.ToSlash(strings.Trim(ws.ContentDir, "/"))
		if ws.URLPrefix == "" {
			// Derive URL prefix from the last segment of content_dir (e.g. content/blog -> /blog).
			ws.URLPrefix = "/" + filepath.Base(ws.ContentDir)
		}
		ws.URLPrefix = "/" + strings.Trim(ws.URLPrefix, "/")
	}
	return ws
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return p
		}
		if p == "~" {
			return home
		}
		return filepath.Join(home, p[2:])
	}
	return p
}
