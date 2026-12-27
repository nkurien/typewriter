package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nkurien/typewriter/internal/preview"
	"github.com/nkurien/typewriter/internal/workspace"
)

func TestManagerConcurrentActivateCleansUpDuplicateRuntimes(t *testing.T) {
	ctx := context.Background()

	var (
		started atomic.Int32
		closed  atomic.Int32
	)

	mgr, err := NewManager(ctx, []WorkspaceSpec{
		{
			Name: "initial",
			Mode: "markdown",
			Path: t.TempDir(),
			Start: func(context.Context) (*Runtime, error) {
				return &Runtime{Name: "initial", Mode: "markdown"}, nil
			},
		},
		{
			Name: "lazy",
			Mode: "hugo",
			Path: t.TempDir(),
			Start: func(context.Context) (*Runtime, error) {
				started.Add(1)
				// Small delay to force concurrent Activate callers to race.
				time.Sleep(25 * time.Millisecond)
				return &Runtime{
					Name: "lazy",
					Mode: "hugo",
					CloseFn: func() error {
						closed.Add(1)
						return nil
					},
				}, nil
			},
		},
	}, "initial")
	if err != nil {
		t.Fatalf("NewManager() error: %v", err)
	}

	const workers = 8
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			if _, err := mgr.Activate(ctx, "lazy"); err != nil {
				t.Errorf("Activate(lazy) error: %v", err)
			}
		}()
	}
	wg.Wait()

	if mgr.Info().WorkspaceName != "lazy" {
		t.Fatalf("active workspace = %q, want lazy", mgr.Info().WorkspaceName)
	}

	if err := mgr.Close(); err != nil {
		t.Fatalf("Close() error: %v", err)
	}

	// Every started runtime (winner + any losing racers) must be closed exactly once.
	if gotStarted, gotClosed := started.Load(), closed.Load(); gotStarted != gotClosed {
		t.Errorf("started %d runtimes but closed %d", gotStarted, gotClosed)
	}
}

func TestPreviewUsesFrontmatterSlugOverride(t *testing.T) {
	siteDir := t.TempDir()
	postsDir := filepath.Join(siteDir, "content", "posts")
	if err := os.MkdirAll(postsDir, 0o755); err != nil {
		t.Fatalf("mkdir posts: %v", err)
	}

	postContent := "---\ntitle: \"Custom URL\"\ndate: 2026-04-12\nslug: custom-permalink\n---\n\nBody.\n"
	if err := os.WriteFile(filepath.Join(postsDir, "file-slug.md"), []byte(postContent), 0o644); err != nil {
		t.Fatalf("write post: %v", err)
	}

	renderer := &fakeRenderer{
		preview: preview.Preview{ArticleHTML: `<article class="post-single"><h1>Custom URL</h1></article>`},
	}
	srv := New(
		workspace.NewHugoWorkspace(siteDir),
		renderer,
		nil,
		AppInfo{WorkspaceName: "blog", WorkspaceMode: "hugo", SitePath: siteDir},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/preview/file-slug", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/preview/file-slug status=%d body=%s", rec.Code, rec.Body.String())
	}
	if renderer.lastSlug != "custom-permalink" {
		t.Errorf("renderer called with urlSlug=%q, want custom-permalink", renderer.lastSlug)
	}
}
