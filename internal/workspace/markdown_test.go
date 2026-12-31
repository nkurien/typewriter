package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMarkdownWorkspaceDatedFilesAndPlainNotes(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	// Seed a plain Markdown note without frontmatter.
	plainPath := filepath.Join(dir, "2026-04-01-ideas.md")
	if err := os.WriteFile(plainPath, []byte("# Spring Ideas\n\nWrite more often.\n"), 0o644); err != nil {
		t.Fatalf("write plain note: %v", err)
	}

	ws := NewMarkdownWorkspace(dir)
	ws.now = func() time.Time { return time.Date(2026, 4, 15, 8, 0, 0, 0, time.UTC) }

	// Create titled dated entry.
	e1, err := ws.Create(ctx, "Morning Walk")
	if err != nil {
		t.Fatalf("Create #1 error: %v", err)
	}
	if e1.Slug != "2026-04-15-morning-walk" || e1.Date != "2026-04-15" || e1.Draft {
		t.Errorf("unexpected entry #1: %+v", e1)
	}

	// Create untitled dated entry -> uses pure YYYY-MM-DD filename.
	e2, err := ws.Create(ctx, "")
	if err != nil {
		t.Fatalf("Create #2 error: %v", err)
	}
	if e2.Slug != "2026-04-15" || e2.Title != "2026-04-15" {
		t.Errorf("unexpected untitled entry: %+v", e2)
	}

	// List returns newest first and infers date + heading on plain note.
	list, err := ws.List(ctx)
	if err != nil {
		t.Fatalf("List() error: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("List len = %d, want 3", len(list))
	}
	plain, err := ws.Get(ctx, "2026-04-01-ideas")
	if err != nil {
		t.Fatalf("Get plain note error: %v", err)
	}
	if plain.Date != "2026-04-01" || plain.Title != "Spring Ideas" {
		t.Errorf("plain note inferred Date=%q Title=%q", plain.Date, plain.Title)
	}

	// Upload image asset into journal entry.
	asset, err := ws.SaveAsset(ctx, e1.Slug, "River Photo.PNG", []byte("img"))
	if err != nil {
		t.Fatalf("SaveAsset() error: %v", err)
	}
	if asset.Filename != "river-photo.png" || asset.MarkdownURL != "assets/2026-04-15-morning-walk/river-photo.png" {
		t.Errorf("unexpected asset: %+v", asset)
	}

	// Reject unsupported file extensions.
	if _, err := ws.SaveAsset(ctx, e1.Slug, "script.exe", []byte("bad")); !errors.Is(err, ErrUnsupportedAsset) {
		t.Errorf("expected ErrUnsupportedAsset, got %v", err)
	}
}

func TestMarkdownWorkspaceTemplatesConfigAndDotfile(t *testing.T) {
	ctx := context.Background()
	fixedNow := func() time.Time { return time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC) }

	// 1. Auto-discovered .typewriter-template.md inside the workspace folder.
	dotDir := t.TempDir()
	dotTemplate := "yesterday - \ntoday - \n"
	if err := os.WriteFile(filepath.Join(dotDir, TemplateFilename), []byte(dotTemplate), 0o644); err != nil {
		t.Fatalf("write dotfile template: %v", err)
	}

	wsDot := NewMarkdownWorkspace(dotDir)
	wsDot.now = fixedNow
	entry, err := wsDot.Create(ctx, "")
	if err != nil {
		t.Fatalf("Create() with dotfile template error: %v", err)
	}
	if entry.Slug != "2026-12-31" {
		t.Errorf("Slug = %q, want 2026-12-31", entry.Slug)
	}
	if entry.Body != dotTemplate {
		t.Errorf("Body = %q, want %q", entry.Body, dotTemplate)
	}

	// Ensure .typewriter-template.md is hidden from List().
	list, err := wsDot.List(ctx)
	if err != nil {
		t.Fatalf("List() error: %v", err)
	}
	if len(list) != 1 || list[0].Slug != "2026-12-31" {
		t.Errorf("List() unexpectedly included template dotfile: %+v", list)
	}

	// 2. Explicit config template takes precedence over dotfile.
	inlineTmpl := "yesterday -\ntoday -\nblockers -\n"
	wsCfg := NewMarkdownWorkspaceWithTemplate(dotDir, inlineTmpl)
	wsCfg.now = fixedNow
	entry2, err := wsCfg.Create(ctx, "Standup")
	if err != nil {
		t.Fatalf("Create() with inline template error: %v", err)
	}
	if entry2.Slug != "2026-12-31-standup" || entry2.Body != inlineTmpl {
		t.Errorf("unexpected inline template entry: slug=%q body=%q", entry2.Slug, entry2.Body)
	}
}

func TestHugoWorkspaceSaveAssetFlatAndBundle(t *testing.T) {
	ctx := context.Background()
	siteDir := t.TempDir()
	ws := NewHugoWorkspace(siteDir)

	flat, err := ws.Create(ctx, "Flat Post")
	if err != nil {
		t.Fatalf("Create flat post: %v", err)
	}

	a1, err := ws.SaveAsset(ctx, flat.Slug, "Diagram.png", []byte("png1"))
	if err != nil {
		t.Fatalf("SaveAsset flat #1: %v", err)
	}
	if a1.MarkdownURL != "/images/posts/flat-post/diagram.png" {
		t.Errorf("flat MarkdownURL = %q", a1.MarkdownURL)
	}
	if _, err := os.Stat(filepath.Join(siteDir, "static", "images", "posts", "flat-post", "diagram.png")); err != nil {
		t.Errorf("expected image in static/images/posts/flat-post: %v", err)
	}

	// Collision appends -2.
	a2, err := ws.SaveAsset(ctx, flat.Slug, "Diagram.png", []byte("png2"))
	if err != nil {
		t.Fatalf("SaveAsset flat #2: %v", err)
	}
	if a2.Filename != "diagram-2.png" {
		t.Errorf("expected collision filename diagram-2.png, got %q", a2.Filename)
	}

	// Page bundle stores image right beside index.md.
	bundleDir := filepath.Join(siteDir, "content", "posts", "photo-trip")
	if err := os.MkdirAll(bundleDir, 0o755); err != nil {
		t.Fatalf("mkdir bundle: %v", err)
	}
	if err := os.WriteFile(filepath.Join(bundleDir, "index.md"), []byte("---\ntitle: Trip\n---\n"), 0o644); err != nil {
		t.Fatalf("write bundle: %v", err)
	}

	ab, err := ws.SaveAsset(ctx, "photo-trip", "Kyoto.webp", []byte("webp"))
	if err != nil {
		t.Fatalf("SaveAsset bundle: %v", err)
	}
	if ab.MarkdownURL != "kyoto.webp" || ab.PreviewURL != "/site/posts/photo-trip/kyoto.webp" {
		t.Errorf("unexpected bundle asset: %+v", ab)
	}
	if _, err := os.Stat(filepath.Join(bundleDir, "kyoto.webp")); err != nil {
		t.Errorf("expected bundle image beside index.md: %v", err)
	}
}
