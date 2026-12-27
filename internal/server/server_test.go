package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/nkurien/typewriter/internal/hugo"
	"github.com/nkurien/typewriter/internal/workspace"
)

type fakeRenderer struct {
	gen         uint64
	lastSlug    string
	lastAfter   uint64
	preview     hugo.Preview
	renderErr   error
	proxyResult string
}

func (f *fakeRenderer) BuildGeneration() uint64 { return f.gen }

func (f *fakeRenderer) Render(_ context.Context, urlSlug string, waitAfterGen uint64) (hugo.Preview, error) {
	f.lastSlug = urlSlug
	f.lastAfter = waitAfterGen
	if f.renderErr != nil {
		return hugo.Preview{}, f.renderErr
	}
	return f.preview, nil
}

func (f *fakeRenderer) ProxyHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, f.proxyResult)
	})
}

func TestServerAPILifecycle(t *testing.T) {
	ws := workspace.NewHugoWorkspace(t.TempDir())
	renderer := &fakeRenderer{
		gen: 7,
		preview: hugo.Preview{
			ArticleHTML: `<article class="post-single"><h1>Hello</h1></article>`,
			Stylesheets: []string{"/hugo/assets/css/papermod.css"},
		},
		proxyResult: "body { color: #222; }",
	}
	staticFS := fstest.MapFS{
		"index.html": {Data: []byte("<!doctype html><title>typewriter</title>")},
	}

	srv := New(
		ws,
		renderer,
		staticFS,
		AppInfo{WorkspaceName: "blog", WorkspaceMode: "hugo", SitePath: "/tmp/site"},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)

	// 1. Create a post.
	createReq := httptest.NewRequest(http.MethodPost, "/api/posts", strings.NewReader(`{"title":"Morning Notes"}`))
	createRec := httptest.NewRecorder()
	srv.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/posts status = %d, body = %s", createRec.Code, createRec.Body.String())
	}

	var created struct {
		Post     workspace.Post `json:"post"`
		BuildGen uint64         `json:"buildGen"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if created.Post.Slug != "morning-notes" || !created.Post.Draft || created.BuildGen != 7 {
		t.Fatalf("unexpected created payload: %+v", created)
	}

	// 2. Save edits to the post.
	savePayload, _ := json.Marshal(workspace.PostUpdate{
		Title:       "Morning Notes",
		Date:        "2026-04-20",
		Draft:       false,
		Tags:        []string{"notes", "go"},
		Description: "Quiet morning writing.",
		Body:        "Coffee and prose.",
	})
	saveReq := httptest.NewRequest(http.MethodPut, "/api/posts/morning-notes", bytes.NewReader(savePayload))
	saveRec := httptest.NewRecorder()
	srv.ServeHTTP(saveRec, saveReq)
	if saveRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/posts/morning-notes status = %d, body = %s", saveRec.Code, saveRec.Body.String())
	}

	// 3. Preview endpoint passes through afterGen and returns extracted HTML.
	prevReq := httptest.NewRequest(http.MethodGet, "/api/preview/morning-notes?after=7", nil)
	prevRec := httptest.NewRecorder()
	srv.ServeHTTP(prevRec, prevReq)
	if prevRec.Code != http.StatusOK {
		t.Fatalf("GET /api/preview status = %d, body = %s", prevRec.Code, prevRec.Body.String())
	}
	if renderer.lastSlug != "morning-notes" || renderer.lastAfter != 7 {
		t.Errorf("renderer called with slug=%q after=%d", renderer.lastSlug, renderer.lastAfter)
	}

	// 4. Proxied Hugo assets work.
	assetReq := httptest.NewRequest(http.MethodGet, "/hugo/assets/css/papermod.css", nil)
	assetRec := httptest.NewRecorder()
	srv.ServeHTTP(assetRec, assetReq)
	if assetRec.Code != http.StatusOK || !strings.Contains(assetRec.Body.String(), "color: #222") {
		t.Errorf("GET /hugo asset status=%d body=%q", assetRec.Code, assetRec.Body.String())
	}

	// 5. Embedded UI index serves cleanly.
	uiReq := httptest.NewRequest(http.MethodGet, "/", nil)
	uiRec := httptest.NewRecorder()
	srv.ServeHTTP(uiRec, uiReq)
	if uiRec.Code != http.StatusOK || !strings.Contains(uiRec.Body.String(), "typewriter") {
		t.Errorf("GET / status=%d body=%q", uiRec.Code, uiRec.Body.String())
	}

	// 6. Missing post returns 404.
	missingReq := httptest.NewRequest(http.MethodGet, "/api/posts/does-not-exist", nil)
	missingRec := httptest.NewRecorder()
	srv.ServeHTTP(missingRec, missingReq)
	if missingRec.Code != http.StatusNotFound {
		t.Errorf("GET missing status = %d, want 404", missingRec.Code)
	}

	// 7. Meta and list endpoints return expected structures.
	metaReq := httptest.NewRequest(http.MethodGet, "/api/meta", nil)
	metaRec := httptest.NewRecorder()
	srv.ServeHTTP(metaRec, metaReq)
	if metaRec.Code != http.StatusOK || !strings.Contains(metaRec.Body.String(), `"workspaceName":"blog"`) {
		t.Errorf("GET /api/meta status=%d body=%q", metaRec.Code, metaRec.Body.String())
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/posts", nil)
	listRec := httptest.NewRecorder()
	srv.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK || !strings.Contains(listRec.Body.String(), `"morning-notes"`) {
		t.Errorf("GET /api/posts status=%d body=%q", listRec.Code, listRec.Body.String())
	}

	// 8. Invalid JSON and invalid raw YAML return 400 Bad Request.
	badJSONReq := httptest.NewRequest(http.MethodPost, "/api/posts", strings.NewReader(`{not json`))
	badJSONRec := httptest.NewRecorder()
	srv.ServeHTTP(badJSONRec, badJSONReq)
	if badJSONRec.Code != http.StatusBadRequest {
		t.Errorf("POST invalid JSON status = %d, want 400", badJSONRec.Code)
	}

	badYAMLPayload, _ := json.Marshal(workspace.PostUpdate{
		UseRawYAML:     true,
		RawFrontmatter: "title: [unclosed",
		Body:           "Hello",
	})
	badYAMLReq := httptest.NewRequest(http.MethodPut, "/api/posts/morning-notes", bytes.NewReader(badYAMLPayload))
	badYAMLRec := httptest.NewRecorder()
	srv.ServeHTTP(badYAMLRec, badYAMLReq)
	if badYAMLRec.Code != http.StatusBadRequest {
		t.Errorf("PUT invalid raw YAML status = %d, want 400", badYAMLRec.Code)
	}

	// 9. Delete post returns 204.
	delReq := httptest.NewRequest(http.MethodDelete, "/api/posts/morning-notes", nil)
	delRec := httptest.NewRecorder()
	srv.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusNoContent {
		t.Errorf("DELETE status = %d, want 204", delRec.Code)
	}
}
