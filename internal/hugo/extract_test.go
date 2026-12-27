package hugo

import (
	"errors"
	"strings"
	"testing"
)

func TestExtractPreviewPaperModFixture(t *testing.T) {
	fixture := `<!DOCTYPE html>
<html lang="en-gb" data-theme="light">
<head>
  <title>Calm Writing | Nathan</title>
  <link rel="stylesheet" href="http://127.0.0.1:54321/assets/css/stylesheet.abc.css">
  <link rel="stylesheet" href="/css/custom.css">
  <link rel="icon" href="/favicon.ico">
  <style>.custom-note { color: red; }</style>
</head>
<body>
  <header class="header"><nav>Site Nav</nav></header>
  <main class="main">
    <article class="post-single">
      <header class="post-header">
        <h1 class="post-title">Calm Writing</h1>
        <div class="post-description">A quiet writing room.</div>
      </header>
      <div class="post-content">
        <p>Check out <a href="#section-1">Section 1</a> and <a href="https://go.dev">Go</a>.</p>
        <p><img src="kyoto.jpg" alt="Kyoto"></p>
        <p><img src="/images/banner.png" srcset="/images/banner.png 1x, /images/banner@2x.png 2x"></p>
        <script>alert("should be stripped")</script>
      </div>
    </article>
  </main>
</body>
</html>`

	preview, err := ExtractPreview(
		strings.NewReader(fixture),
		"/posts/calm-writing/",
		"http://127.0.0.1:54321",
		"/hugo",
	)
	if err != nil {
		t.Fatalf("ExtractPreview() error: %v", err)
	}

	if preview.Title != "Calm Writing | Nathan" {
		t.Errorf("Title = %q, want %q", preview.Title, "Calm Writing | Nathan")
	}

	if len(preview.Stylesheets) != 2 {
		t.Fatalf("Stylesheets = %v, want 2 entries", preview.Stylesheets)
	}
	if preview.Stylesheets[0] != "/hugo/assets/css/stylesheet.abc.css" {
		t.Errorf("Stylesheets[0] = %q", preview.Stylesheets[0])
	}
	if preview.Stylesheets[1] != "/hugo/css/custom.css" {
		t.Errorf("Stylesheets[1] = %q", preview.Stylesheets[1])
	}

	if len(preview.InlineCSS) != 1 || !strings.Contains(preview.InlineCSS[0], ".custom-note") {
		t.Errorf("unexpected InlineCSS: %v", preview.InlineCSS)
	}

	// Verify article HTML content and rewrites.
	for _, want := range []string{
		`<article class="post-single">`,
		`<h1 class="post-title">Calm Writing</h1>`,
		`<div class="post-description">A quiet writing room.</div>`,
		`href="#section-1"`,
		`href="https://go.dev"`,
		`src="/hugo/posts/calm-writing/kyoto.jpg"`,
		`src="/hugo/images/banner.png"`,
		`srcset="/hugo/images/banner.png 1x, /hugo/images/banner@2x.png 2x"`,
	} {
		if !strings.Contains(preview.ArticleHTML, want) {
			t.Errorf("ArticleHTML missing %q:\n%s", want, preview.ArticleHTML)
		}
	}

	// Verify nav chrome and inline scripts were excluded.
	for _, unwanted := range []string{"Site Nav", "<script>", "alert("} {
		if strings.Contains(preview.ArticleHTML, unwanted) {
			t.Errorf("ArticleHTML unexpectedly contained %q", unwanted)
		}
	}
}

func TestExtractPreviewReturnsErrorWhenNoArticleOrMain(t *testing.T) {
	_, err := ExtractPreview(strings.NewReader("<html><body><p>Empty</p></body></html>"), "/posts/x/", "", "/hugo")
	if !errors.Is(err, ErrArticleNotFound) {
		t.Errorf("err = %v, want ErrArticleNotFound", err)
	}
}
