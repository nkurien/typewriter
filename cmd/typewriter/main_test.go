package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/nkurien/typewriter/internal/config"
)

func TestBuildWorkspaceSpecs(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{
		DefaultWorkspace: "blog",
		Workspaces: []config.WorkspaceConfig{
			{Name: "blog", Mode: config.ModeHugo, Path: "/tmp/blog", ContentDir: "content/posts", URLPrefix: "/posts"},
			{Name: "journal", Mode: config.ModeMarkdown, Path: "/tmp/journal"},
		},
	}

	// Normal config mode exposes all configured workspaces.
	allSpecs := buildWorkspaceSpecs(cfg, cfg.Workspaces[0], false, logger)
	if len(allSpecs) != 2 || allSpecs[0].ContentDir != "content/posts" || allSpecs[1].Name != "journal" {
		t.Fatalf("unexpected specs from config: %+v", allSpecs)
	}

	// Ad-hoc --site flag builds only the single requested workspace.
	adHoc := config.WorkspaceConfig{Name: "notes", Mode: config.ModeMarkdown, Path: "/tmp/notes"}
	singleSpecs := buildWorkspaceSpecs(cfg, adHoc, true, logger)
	if len(singleSpecs) != 1 || singleSpecs[0].Name != "notes" || singleSpecs[0].Mode != config.ModeMarkdown {
		t.Fatalf("unexpected ad-hoc specs: %+v", singleSpecs)
	}
}

func TestStartWorkspaceRuntime(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Markdown mode creates the target folder automatically if missing.
	journalDir := filepath.Join(t.TempDir(), "nested", "journal")
	rt, err := startWorkspaceRuntime(ctx, config.WorkspaceConfig{
		Name: "journal",
		Mode: config.ModeMarkdown,
		Path: journalDir,
	}, logger)
	if err != nil {
		t.Fatalf("startWorkspaceRuntime(markdown) error: %v", err)
	}
	defer func() { _ = rt.CloseFn() }()

	if info, err := os.Stat(journalDir); err != nil || !info.IsDir() {
		t.Errorf("expected markdown directory %q to be created", journalDir)
	}

	// Hugo mode fails cleanly when the site directory does not exist.
	missingHugo := filepath.Join(t.TempDir(), "does-not-exist")
	if _, err := startWorkspaceRuntime(ctx, config.WorkspaceConfig{
		Name: "blog",
		Mode: config.ModeHugo,
		Path: missingHugo,
	}, logger); err == nil {
		t.Errorf("expected error for missing Hugo site directory")
	}

	// Unknown mode fails cleanly.
	if _, err := startWorkspaceRuntime(ctx, config.WorkspaceConfig{
		Name: "other",
		Mode: "notion",
		Path: t.TempDir(),
	}, logger); err == nil {
		t.Errorf("expected error for unsupported workspace mode")
	}
}

func TestWithEnvOverride(t *testing.T) {
	base := []string{"PATH=/usr/bin", "GOPROXY=https://proxy.golang.org", "HOME=/tmp"}
	got := withEnvOverride(base, "GOPROXY", "direct")

	count := 0
	for _, kv := range got {
		if kv == "GOPROXY=direct" {
			count++
		}
		if kv == "GOPROXY=https://proxy.golang.org" {
			t.Errorf("old GOPROXY value was not replaced: %v", got)
		}
	}
	if count != 1 {
		t.Errorf("expected exactly one GOPROXY=direct entry, got %v", got)
	}
}
