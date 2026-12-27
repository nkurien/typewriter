package markdown

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nkurien/typewriter/internal/workspace"
)

type stubWorkspace struct {
	post workspace.Post
}

func (s stubWorkspace) List(context.Context) ([]workspace.PostSummary, error) { return nil, nil }
func (s stubWorkspace) Get(context.Context, string) (workspace.Post, error)   { return s.post, nil }
func (s stubWorkspace) Create(context.Context, string) (workspace.Post, error) {
	return workspace.Post{}, nil
}
func (s stubWorkspace) Save(context.Context, string, workspace.PostUpdate) (workspace.Post, error) {
	return workspace.Post{}, nil
}
func (s stubWorkspace) Delete(context.Context, string) error { return nil }

func TestMarkdownRendererGFMAndAssetProxy(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "assets", "note", "pic.png")
	if err := os.MkdirAll(filepath.Dir(imgPath), 0o755); err != nil {
		t.Fatalf("mkdir assets: %v", err)
	}
	if err := os.WriteFile(imgPath, []byte("png-bytes"), 0o644); err != nil {
		t.Fatalf("write image: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".secret"), []byte("nope"), 0o644); err != nil {
		t.Fatalf("write dotfile: %v", err)
	}

	ws := stubWorkspace{
		post: workspace.Post{
			PostSummary: workspace.PostSummary{
				Slug:        "2026-12-27-sunday",
				Title:       "Sunday Reflection",
				Date:        "2026-12-27",
				Description: "Quiet afternoon thoughts.",
				Tags:        []string{"journal", "calm"},
				ReadingTime: 2,
			},
			Body: "## Highlights\n\n- [x] Walked by the river\n- ~~Stress~~ Calm\n\n![River](assets/note/pic.png)\n",
		},
	}

	r := NewRenderer(ws, dir)
	res, err := r.Render(context.Background(), "2026-12-27-sunday", 0)
	if err != nil {
		t.Fatalf("Render() error: %v", err)
	}

	if len(res.Stylesheets) != 1 || res.Stylesheets[0] != "/journal.css" {
		t.Errorf("Stylesheets = %v, want [/journal.css]", res.Stylesheets)
	}
	for _, want := range []string{
		`<article class="post-single">`,
		`<h1 class="post-title">Sunday Reflection</h1>`,
		`<div class="post-description">Quiet afternoon thoughts.</div>`,
		`2026-12-27 · 2 min read`,
		`<h2>Highlights</h2>`,
		`<del>Stress</del>`,
		`type="checkbox"`,
		`src="/site/assets/note/pic.png"`,
		`<span>journal</span>`,
	} {
		if !strings.Contains(res.ArticleHTML, want) {
			t.Errorf("ArticleHTML missing %q:\n%s", want, res.ArticleHTML)
		}
	}

	// Verify asset proxy serves normal assets and blocks dotfiles.
	okRec := httptest.NewRecorder()
	r.ProxyHandler().ServeHTTP(okRec, httptest.NewRequest(http.MethodGet, "/site/assets/note/pic.png", nil))
	if okRec.Code != http.StatusOK || okRec.Body.String() != "png-bytes" {
		t.Errorf("asset proxy status=%d body=%q", okRec.Code, okRec.Body.String())
	}

	dotRec := httptest.NewRecorder()
	r.ProxyHandler().ServeHTTP(dotRec, httptest.NewRequest(http.MethodGet, "/site/.secret", nil))
	if dotRec.Code != http.StatusNotFound {
		t.Errorf("dotfile proxy status=%d, want 404", dotRec.Code)
	}
}
