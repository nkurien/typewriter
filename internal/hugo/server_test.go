package hugo

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSupervisedHugoServerRenderAndLiveRebuild(t *testing.T) {
	if _, err := exec.LookPath("hugo"); err != nil {
		t.Skip("hugo binary not installed")
	}

	siteDir := t.TempDir()
	mustWrite(t, filepath.Join(siteDir, "hugo.toml"), `
baseURL = "https://example.org/"
languageCode = "en-gb"
title = "Test Blog"
`)
	mustWrite(t, filepath.Join(siteDir, "layouts", "index.html"), `<!DOCTYPE html><html><body>Home</body></html>`)
	mustWrite(t, filepath.Join(siteDir, "layouts", "_default", "single.html"), `<!DOCTYPE html>
<html>
<head>
  <title>{{ .Title }}</title>
  <link rel="stylesheet" href="/css/site.css">
</head>
<body>
  <article class="post-single">
    <header class="post-header">
      <h1 class="post-title">{{ .Title }}</h1>
      <div class="post-description">{{ .Description }}</div>
    </header>
    <div class="post-content">{{ .Content }}</div>
  </article>
</body>
</html>`)
	mustWrite(t, filepath.Join(siteDir, "static", "css", "site.css"), `body { font-family: Georgia, serif; }`)

	postPath := filepath.Join(siteDir, "content", "posts", "hello.md")
	mustWrite(t, postPath, `---
title: "Hello Draft"
date: 2026-04-12
draft: true
description: "Initial subtitle"
---

First version of the prose.
`)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv, err := Start(ctx, siteDir, logger)
	if err != nil {
		t.Fatalf("Start() error: %v", err)
	}
	defer func() {
		if err := srv.Close(); err != nil {
			t.Errorf("Close() error: %v", err)
		}
	}()

	// Initial render of a draft post (proves -D is active).
	preview, err := srv.Render(ctx, "hello", 0)
	if err != nil {
		t.Fatalf("Render(hello) error: %v", err)
	}
	if !strings.Contains(preview.ArticleHTML, "First version of the prose.") {
		t.Errorf("expected initial prose in ArticleHTML:\n%s", preview.ArticleHTML)
	}
	if len(preview.Stylesheets) != 1 || preview.Stylesheets[0] != "/hugo/css/site.css" {
		t.Errorf("unexpected Stylesheets: %v", preview.Stylesheets)
	}

	// Verify asset proxy serves the stylesheet through /hugo/css/site.css.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/hugo/css/site.css", nil)
	srv.ProxyHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Georgia") {
		t.Errorf("proxy status=%d body=%q", rec.Code, rec.Body.String())
	}

	// Edit post on disk and verify live rebuild propagates cleanly.
	genBefore := srv.BuildGeneration()
	mustWrite(t, postPath, `---
title: "Hello Updated"
date: 2026-04-12
draft: true
description: "Updated subtitle"
---

Second version of the prose.
`)

	updated, err := srv.Render(ctx, "hello", genBefore)
	if err != nil {
		t.Fatalf("Render(hello) after edit error: %v\nlogs:\n%s", err, srv.recentLogs())
	}
	if !strings.Contains(updated.ArticleHTML, "Second version of the prose.") {
		t.Errorf("expected updated prose after rebuild (genBefore=%d genAfter=%d):\n%s\n\nhugo logs:\n%s",
			genBefore, srv.BuildGeneration(), updated.ArticleHTML, srv.recentLogs())
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
