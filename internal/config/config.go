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
	ModeHugo             = "hugo"
	ModeMarkdown         = "markdown"
)

// WorkspaceConfig describes a configured writing workspace.
// v1 supports mode "hugo"; v2 will add mode "markdown" (e.g. a local journal).
type WorkspaceConfig struct {
	Name string `yaml:"name"`
	Mode string `yaml:"mode"`
	Path string `yaml:"path"`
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

// DefaultConfig returns sensible defaults when no config file exists yet.
func DefaultConfig() Config {
	home, _ := os.UserHomeDir()
	defaultSite := filepath.Join(home, "desktop", "personal-website")
	return Config{
		DefaultWorkspace: DefaultWorkspaceName,
		Port:             DefaultPort,
		Workspaces: []WorkspaceConfig{
			{
				Name: DefaultWorkspaceName,
				Mode: ModeHugo,
				Path: defaultSite,
			},
		},
	}
}

// Load reads config from path (or DefaultPath if empty).
// A missing file is not an error — DefaultConfig is returned instead.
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
		mode := modeOverride
		if mode == "" {
			mode = ModeHugo
		}
		return WorkspaceConfig{
			Name: "site",
			Mode: mode,
			Path: expandHome(siteOverride),
		}, nil
	}

	target := name
	if target == "" {
		target = c.DefaultWorkspace
	}

	for _, ws := range c.Workspaces {
		if ws.Name == target {
			if ws.Mode == "" {
				ws.Mode = ModeHugo
			}
			ws.Path = expandHome(ws.Path)
			return ws, nil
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
		if cfg.Workspaces[i].Mode == "" {
			cfg.Workspaces[i].Mode = ModeHugo
		}
		cfg.Workspaces[i].Path = expandHome(cfg.Workspaces[i].Path)
	}
	if cfg.DefaultWorkspace == "" {
		cfg.DefaultWorkspace = cfg.Workspaces[0].Name
	}
	return cfg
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
