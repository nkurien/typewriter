package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSlugify(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"Hello World", "hello-world"},
		{"Why I Don't Use VS Code for Prose!", "why-i-dont-use-vs-code-for-prose"},
		{"  Spaces & Punctuation --- 2026  ", "spaces-punctuation-2026"},
		{"   ", "untitled"},
	}

	for _, tc := range cases {
		if got := Slugify(tc.in); got != tc.want {
			t.Errorf("Slugify(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestHugoWorkspaceCRUDAndPageBundles(t *testing.T) {
	ctx := context.Background()
	siteDir := t.TempDir()
	postsDir := filepath.Join(siteDir, "content", "posts")
	if err := os.MkdirAll(filepath.Join(postsDir, "photo-essay"), 0o755); err != nil {
		t.Fatalf("mkdir bundle: %v", err)
	}

	// Seed a section _index.md (must be ignored) and a page bundle.
	if err := os.WriteFile(filepath.Join(postsDir, "_index.md"), []byte("---\ntitle: Posts\n---\n"), 0o644); err != nil {
		t.Fatalf("write _index.md: %v", err)
	}
	bundleContent := "---\ntitle: Photo Essay\ndate: 2026-03-10\ndraft: false\ntags: [photos]\ndescription: Pictures from Kyoto.\nShowToc: true\n---\n\nLook at this view.\n"
	if err := os.WriteFile(filepath.Join(postsDir, "photo-essay", "index.md"), []byte(bundleContent), 0o644); err != nil {
		t.Fatalf("write bundle index.md: %v", err)
	}

	ws := NewHugoWorkspace(siteDir)
	ws.now = func() time.Time { return time.Date(2026, 4, 15, 9, 0, 0, 0, time.UTC) }

	// Create two posts with the same title -> verify collision suffixing.
	p1, err := ws.Create(ctx, "First Draft")
	if err != nil {
		t.Fatalf("Create #1 error: %v", err)
	}
	if p1.Slug != "first-draft" || !p1.Draft || p1.Date != "2026-04-15" {
		t.Errorf("unexpected created post #1: %+v", p1)
	}

	p2, err := ws.Create(ctx, "First Draft")
	if err != nil {
		t.Fatalf("Create #2 error: %v", err)
	}
	if p2.Slug != "first-draft-2" {
		t.Errorf("expected collision slug first-draft-2, got %q", p2.Slug)
	}

	// List should include both flat files and the page bundle, excluding _index.md.
	list, err := ws.List(ctx)
	if err != nil {
		t.Fatalf("List error: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("List len = %d, want 3: %+v", len(list), list)
	}

	// Verify page bundle detection and save preserves unknown fields + stays in bundle.
	bundle, err := ws.Get(ctx, "photo-essay")
	if err != nil {
		t.Fatalf("Get(photo-essay) error: %v", err)
	}
	if !bundle.IsBundle {
		t.Errorf("expected photo-essay IsBundle = true")
	}

	updatedBundle, err := ws.Save(ctx, "photo-essay", PostUpdate{
		Title:       "Kyoto Photo Essay",
		Date:        "2026-03-10",
		Draft:       false,
		Tags:        []string{"photos", "japan"},
		Description: "Updated caption.",
		Body:        "New prose here.",
	})
	if err != nil {
		t.Fatalf("Save(photo-essay) error: %v", err)
	}
	if !updatedBundle.IsBundle || updatedBundle.Title != "Kyoto Photo Essay" {
		t.Errorf("unexpected updated bundle: %+v", updatedBundle)
	}
	if !strings.Contains(updatedBundle.RawFrontmatter, "ShowToc: true") {
		t.Errorf("expected ShowToc to be preserved in bundle frontmatter:\n%s", updatedBundle.RawFrontmatter)
	}

	// Delete flat post and page bundle.
	if err := ws.Delete(ctx, "first-draft-2"); err != nil {
		t.Fatalf("Delete flat post error: %v", err)
	}
	if _, err := ws.Get(ctx, "first-draft-2"); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound after delete, got %v", err)
	}

	if err := ws.Delete(ctx, "photo-essay"); err != nil {
		t.Fatalf("Delete bundle error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(postsDir, "photo-essay")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected bundle directory to be removed")
	}
}

func TestHugoWorkspaceRejectsPathTraversal(t *testing.T) {
	ctx := context.Background()
	ws := NewHugoWorkspace(t.TempDir())

	badSlugs := []string{"../secret", "a/b", `a\b`, ".hidden", "_index", "..", ""}
	for _, bad := range badSlugs {
		if _, err := ws.Get(ctx, bad); !errors.Is(err, ErrInvalidSlug) {
			t.Errorf("Get(%q) err = %v, want ErrInvalidSlug", bad, err)
		}
		if err := ws.Delete(ctx, bad); !errors.Is(err, ErrInvalidSlug) {
			t.Errorf("Delete(%q) err = %v, want ErrInvalidSlug", bad, err)
		}
	}
}
