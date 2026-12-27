package workspace

import (
	"errors"
	"strings"
	"testing"
)

func TestSplitAndFormatDocumentRoundTrip(t *testing.T) {
	input := "---\ntitle: \"Calm Writing\"\ndate: 2026-04-12\ndraft: true\ntags: [writing, go]\ndescription: A short note.\n---\n\nHello world.\n\nSecond paragraph.\n"

	fm, hasFM, body := SplitDocument(input)
	if !hasFM {
		t.Fatalf("expected hasFrontmatter = true")
	}
	if !strings.Contains(fm, "title: \"Calm Writing\"") {
		t.Errorf("unexpected frontmatter: %q", fm)
	}
	if body != "Hello world.\n\nSecond paragraph.\n" {
		t.Errorf("unexpected body: %q", body)
	}

	rebuilt := FormatDocument(fm, body)
	if rebuilt != input {
		t.Errorf("round-trip mismatch:\ngot:\n%q\nwant:\n%q", rebuilt, input)
	}
}

func TestUpdateFrontmatterPreservesUnknownFieldsAndComments(t *testing.T) {
	original := `# Post metadata
title: "Old Title"
date: 2026-04-12
draft: true
tags:
  - old
description: Old desc
ShowToc: true
cover:
  image: "/images/hero.png"
  alt: "Hero image"
aliases:
  - /legacy-post/
`

	updated, err := UpdateFrontmatter(original, Metadata{
		Title:       "New Title: With Colon",
		Date:        "2026-05-01",
		Draft:       false,
		Tags:        []string{"go", "hugo"},
		Description: "Updated summary",
	})
	if err != nil {
		t.Fatalf("UpdateFrontmatter() error: %v", err)
	}

	// Verify unknown fields and comment survived untouched.
	for _, want := range []string{
		"# Post metadata",
		"ShowToc: true",
		"image: \"/images/hero.png\"",
		"alt: \"Hero image\"",
		"/legacy-post/",
		"date: 2026-05-01",
		"draft: false",
	} {
		if !strings.Contains(updated, want) {
			t.Errorf("updated YAML missing %q:\n%s", want, updated)
		}
	}

	// Verify parsed fields match the update.
	meta, err := ParseMetadata(updated)
	if err != nil {
		t.Fatalf("ParseMetadata() error: %v", err)
	}
	if meta.Title != "New Title: With Colon" {
		t.Errorf("Title = %q, want %q", meta.Title, "New Title: With Colon")
	}
	if meta.Date != "2026-05-01" {
		t.Errorf("Date = %q, want 2026-05-01", meta.Date)
	}
	if meta.Draft {
		t.Errorf("Draft = true, want false")
	}
	if meta.Description != "Updated summary" {
		t.Errorf("Description = %q, want Updated summary", meta.Description)
	}
	if len(meta.Tags) != 2 || meta.Tags[0] != "go" || meta.Tags[1] != "hugo" {
		t.Errorf("Tags = %v, want [go hugo]", meta.Tags)
	}
}

func TestUpdateFrontmatterPreservesUnchangedFullTimestamp(t *testing.T) {
	original := "title: Hello\ndate: 2026-04-12T10:30:00+01:00\ndraft: false\n"

	updated, err := UpdateFrontmatter(original, Metadata{
		Title: "Hello World",
		Date:  "2026-04-12",
		Draft: false,
	})
	if err != nil {
		t.Fatalf("UpdateFrontmatter() error: %v", err)
	}

	if !strings.Contains(updated, "date: 2026-04-12T10:30:00+01:00") {
		t.Errorf("expected full timestamp to be preserved, got:\n%s", updated)
	}
}

func TestValidateRawFrontmatterRejectsInvalidYAML(t *testing.T) {
	if err := ValidateRawFrontmatter("title: [unclosed"); !errors.Is(err, ErrInvalidFrontmatter) {
		t.Errorf("expected ErrInvalidFrontmatter, got %v", err)
	}
	if err := ValidateRawFrontmatter("- just a list"); !errors.Is(err, ErrInvalidFrontmatter) {
		t.Errorf("expected ErrInvalidFrontmatter for non-mapping root, got %v", err)
	}
	if err := ValidateRawFrontmatter("title: Fine\ndraft: true\n"); err != nil {
		t.Errorf("unexpected error for valid YAML: %v", err)
	}
}
