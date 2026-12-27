package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTOMLFrontmatterRoundTripAndPreservation(t *testing.T) {
	raw := "+++\n# Site note\ntitle = 'Original Post'\ndate = 2026-04-12T09:15:00Z\ndraft = true\ntags = [\n  'go',\n  'hugo',\n]\ndescription = 'Initial subtitle'\nShowToc = true\n\n[cover]\nimage = '/images/hero.png'\n+++\n\nBody paragraph.\n"

	fm, format, body := SplitDocumentWithFormat(raw)
	if format != FormatTOML {
		t.Fatalf("format = %q, want %q", format, FormatTOML)
	}
	if body != "Body paragraph.\n" {
		t.Fatalf("body = %q", body)
	}

	meta, err := ParseMetadataWithFormat(fm, format)
	if err != nil {
		t.Fatalf("ParseMetadataWithFormat error: %v", err)
	}
	if meta.Title != "Original Post" || meta.Date != "2026-04-12" || !meta.Draft {
		t.Errorf("unexpected parsed TOML meta: %+v", meta)
	}
	if len(meta.Tags) != 2 || meta.Tags[0] != "go" || meta.Tags[1] != "hugo" {
		t.Errorf("unexpected TOML tags: %v", meta.Tags)
	}

	updatedFM, err := UpdateFrontmatterWithFormat(fm, format, Metadata{
		Title:       `Updated "Quoted" Post`,
		Date:        "2026-04-12", // same calendar date -> should preserve full timestamp
		Draft:       false,
		Tags:        []string{"go", "toml"},
		Description: "Updated summary",
	})
	if err != nil {
		t.Fatalf("UpdateFrontmatterWithFormat error: %v", err)
	}

	for _, want := range []string{
		"# Site note",
		"date = 2026-04-12T09:15:00Z",
		"draft = false",
		`tags = ["go", "toml"]`,
		"ShowToc = true",
		"[cover]",
		"image = '/images/hero.png'",
	} {
		if !strings.Contains(updatedFM, want) {
			t.Errorf("updated TOML missing %q:\n%s", want, updatedFM)
		}
	}

	rebuilt := FormatDocumentWithStyle(format, updatedFM, body)
	if !strings.HasPrefix(rebuilt, "+++\n") || !strings.Contains(rebuilt, "\n+++\n\nBody paragraph.\n") {
		t.Errorf("expected +++ TOML delimiters in rebuilt doc:\n%s", rebuilt)
	}
}

func TestTOMLPostWorksEndToEndInHugoWorkspace(t *testing.T) {
	ctx := context.Background()
	siteDir := t.TempDir()
	blogDir := filepath.Join(siteDir, "content", "blog")
	if err := os.MkdirAll(blogDir, 0o755); err != nil {
		t.Fatalf("mkdir content/blog: %v", err)
	}

	postFile := filepath.Join(blogDir, "toml-note.md")
	initial := "+++\ntitle = 'TOML Note'\ndate = 2026-05-01\ndraft = true\n+++\n\nHello from TOML.\n"
	if err := os.WriteFile(postFile, []byte(initial), 0o644); err != nil {
		t.Fatalf("write toml post: %v", err)
	}

	ws := NewHugoWorkspaceWithOptions(siteDir, "content/blog", "/blog")
	post, err := ws.Get(ctx, "toml-note")
	if err != nil {
		t.Fatalf("Get() error: %v", err)
	}
	if post.Title != "TOML Note" || post.Date != "2026-05-01" || !post.Draft {
		t.Fatalf("unexpected TOML post: %+v", post)
	}

	saved, err := ws.Save(ctx, "toml-note", PostUpdate{
		Title:       "TOML Note Edited",
		Date:        "2026-05-02",
		Draft:       false,
		Tags:        []string{"notes"},
		Description: "Edited description",
		Body:        "Updated TOML body.",
	})
	if err != nil {
		t.Fatalf("Save() error: %v", err)
	}
	if saved.Title != "TOML Note Edited" || saved.Draft {
		t.Errorf("unexpected saved TOML post: %+v", saved)
	}

	rawAfter, err := os.ReadFile(postFile)
	if err != nil {
		t.Fatalf("read saved file: %v", err)
	}
	if !strings.HasPrefix(string(rawAfter), "+++\n") {
		t.Errorf("expected saved file to preserve +++ TOML delimiters:\n%s", string(rawAfter))
	}
}

func TestValidateRawTOMLRejectsMalformedSyntax(t *testing.T) {
	if err := ValidateRawTOMLFrontmatter(`title = "unclosed`); !errors.Is(err, ErrInvalidFrontmatter) {
		t.Errorf("expected ErrInvalidFrontmatter for unclosed string, got %v", err)
	}
	if err := ValidateRawTOMLFrontmatter(`tags = ["a", "b"`); !errors.Is(err, ErrInvalidFrontmatter) {
		t.Errorf("expected ErrInvalidFrontmatter for unclosed array, got %v", err)
	}
	if err := ValidateRawTOMLFrontmatter(`not a key value line`); !errors.Is(err, ErrInvalidFrontmatter) {
		t.Errorf("expected ErrInvalidFrontmatter for invalid line, got %v", err)
	}
}

func TestCRLFRoundTripAndMalformedYAMLSkippedInList(t *testing.T) {
	// CRLF round-trip normalises line endings cleanly without losing content.
	crlf := "---\r\ntitle: \"Windows File\"\r\ndate: 2026-04-12\r\ndraft: false\r\n---\r\n\r\nLine 1.\r\nLine 2.\r\n"
	fm, format, body := SplitDocumentWithFormat(crlf)
	if format != FormatYAML {
		t.Fatalf("format = %q, want yaml", format)
	}
	if body != "Line 1.\nLine 2.\n" {
		t.Errorf("body = %q", body)
	}
	meta, err := ParseMetadataWithFormat(fm, format)
	if err != nil || meta.Title != "Windows File" {
		t.Errorf("ParseMetadataWithFormat meta=%+v err=%v", meta, err)
	}

	// Malformed YAML file in content/posts is skipped in List() rather than failing the whole list.
	ctx := context.Background()
	siteDir := t.TempDir()
	ws := NewHugoWorkspace(siteDir)
	if _, err := ws.Create(ctx, "Good Post"); err != nil {
		t.Fatalf("Create good post: %v", err)
	}
	badPath := filepath.Join(siteDir, "content", "posts", "broken.md")
	if err := os.WriteFile(badPath, []byte("---\ntitle: [unclosed\n---\n\nHi\n"), 0o644); err != nil {
		t.Fatalf("write broken post: %v", err)
	}

	list, err := ws.List(ctx)
	if err != nil {
		t.Fatalf("List() unexpected error: %v", err)
	}
	if len(list) != 1 || list[0].Slug != "good-post" {
		t.Errorf("expected only good-post in List(), got %+v", list)
	}
}
