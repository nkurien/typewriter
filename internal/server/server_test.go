package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/nkurien/typewriter/internal/markdown"
	"github.com/nkurien/typewriter/internal/preview"
	"github.com/nkurien/typewriter/internal/workspace"
)

type fakeRenderer struct {
	gen         uint64
	lastSlug    string
	lastAfter   uint64
	preview     preview.Preview
	renderErr   error
	proxyResult string
}

func (f *fakeRenderer) BuildGeneration() uint64 { return f.gen }

func (f *fakeRenderer) Render(_ context.Context, urlSlug string, waitAfterGen uint64) (preview.Preview, error) {
	f.lastSlug = urlSlug
	f.lastAfter = waitAfterGen
	if f.renderErr != nil {
		return preview.Preview{}, f.renderErr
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
		preview: preview.Preview{
			ArticleHTML: `<article class="post-single"><h1>Hello</h1></article>`,
			Stylesheets: []string{"/site/assets/css/papermod.css"},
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

	// 1. Health endpoint responds 200 OK.
	healthRec := httptest.NewRecorder()
	srv.ServeHTTP(healthRec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if healthRec.Code != http.StatusOK || !strings.Contains(healthRec.Body.String(), `"ok":true`) {
		t.Fatalf("GET /api/health status=%d body=%s", healthRec.Code, healthRec.Body.String())
	}

	// 2. Create a post.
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

	// 3. Upload an image asset.
	uploadRec := uploadMultipart(t, srv, "/api/posts/morning-notes/assets", "sketch.png", []byte("fake-png"))
	if uploadRec.Code != http.StatusCreated {
		t.Fatalf("POST asset status = %d, body = %s", uploadRec.Code, uploadRec.Body.String())
	}
	if !strings.Contains(uploadRec.Body.String(), `"/images/posts/morning-notes/sketch.png"`) {
		t.Errorf("unexpected upload response: %s", uploadRec.Body.String())
	}

	// Reject unsupported file extension.
	badUploadRec := uploadMultipart(t, srv, "/api/posts/morning-notes/assets", "malware.sh", []byte("#!/bin/sh"))
	if badUploadRec.Code != http.StatusBadRequest {
		t.Errorf("POST unsupported asset status = %d, want 400", badUploadRec.Code)
	}

	// 4. Live in-memory preview renders immediately with asset URL rewriting.
	liveReq := httptest.NewRequest(http.MethodPost, "/api/preview/live", strings.NewReader(`{"title":"Morning Notes","description":"Sub","body":"**Live** ![pic](/images/posts/morning-notes/sketch.png)","urlSlug":"morning-notes","isBundle":false}`))
	liveRec := httptest.NewRecorder()
	srv.ServeHTTP(liveRec, liveReq)
	if liveRec.Code != http.StatusOK {
		t.Fatalf("POST /api/preview/live status = %d, body = %s", liveRec.Code, liveRec.Body.String())
	}
	if !strings.Contains(liveRec.Body.String(), `\u003cstrong\u003eLive\u003c/strong\u003e`) &&
		!strings.Contains(liveRec.Body.String(), `<strong>Live</strong>`) {
		t.Errorf("unexpected live preview body: %s", liveRec.Body.String())
	}
	if !strings.Contains(liveRec.Body.String(), `/site/images/posts/morning-notes/sketch.png`) {
		t.Errorf("expected rewritten image URL in live preview: %s", liveRec.Body.String())
	}

	// 5. Preview endpoint passes through afterGen and returns extracted HTML.
	prevReq := httptest.NewRequest(http.MethodGet, "/api/preview/morning-notes?after=7", nil)
	prevRec := httptest.NewRecorder()
	srv.ServeHTTP(prevRec, prevReq)
	if prevRec.Code != http.StatusOK {
		t.Fatalf("GET /api/preview status = %d, body = %s", prevRec.Code, prevRec.Body.String())
	}
	if renderer.lastSlug != "morning-notes" || renderer.lastAfter != 7 {
		t.Errorf("renderer called with slug=%q after=%d", renderer.lastSlug, renderer.lastAfter)
	}

	// 5. Proxied site assets work.
	assetReq := httptest.NewRequest(http.MethodGet, "/site/assets/css/papermod.css", nil)
	assetRec := httptest.NewRecorder()
	srv.ServeHTTP(assetRec, assetReq)
	if assetRec.Code != http.StatusOK || !strings.Contains(assetRec.Body.String(), "color: #222") {
		t.Errorf("GET /site asset status=%d body=%q", assetRec.Code, assetRec.Body.String())
	}

	// 6. Embedded UI index serves cleanly.
	uiReq := httptest.NewRequest(http.MethodGet, "/", nil)
	uiRec := httptest.NewRecorder()
	srv.ServeHTTP(uiRec, uiReq)
	if uiRec.Code != http.StatusOK || !strings.Contains(uiRec.Body.String(), "typewriter") {
		t.Errorf("GET / status=%d body=%q", uiRec.Code, uiRec.Body.String())
	}

	// 7. Missing post returns 404.
	missingReq := httptest.NewRequest(http.MethodGet, "/api/posts/does-not-exist", nil)
	missingRec := httptest.NewRecorder()
	srv.ServeHTTP(missingRec, missingReq)
	if missingRec.Code != http.StatusNotFound {
		t.Errorf("GET missing status = %d, want 404", missingRec.Code)
	}

	// 8. Meta and list endpoints return expected structures.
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

	// 9. Invalid JSON and invalid raw YAML return 400 Bad Request.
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

	// 10. Delete post returns 204.
	delReq := httptest.NewRequest(http.MethodDelete, "/api/posts/morning-notes", nil)
	delRec := httptest.NewRecorder()
	srv.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusNoContent {
		t.Errorf("DELETE status = %d, want 204", delRec.Code)
	}
}

func TestMultiWorkspaceSwitchingBetweenHugoAndMarkdown(t *testing.T) {
	ctx := context.Background()
	blogDir := t.TempDir()
	journalDir := t.TempDir()

	mgr, err := NewManager(ctx, []WorkspaceSpec{
		{
			Name: "blog",
			Mode: "hugo",
			Path: blogDir,
			Start: func(context.Context) (*Runtime, error) {
				return &Runtime{
					Name:     "blog",
					Mode:     "hugo",
					Path:     blogDir,
					Store:    workspace.NewHugoWorkspace(blogDir),
					Renderer: &fakeRenderer{preview: preview.Preview{ArticleHTML: "<article>Blog</article>"}},
				}, nil
			},
		},
		{
			Name: "journal",
			Mode: "markdown",
			Path: journalDir,
			Start: func(context.Context) (*Runtime, error) {
				ws := workspace.NewMarkdownWorkspace(journalDir)
				return &Runtime{
					Name:     "journal",
					Mode:     "markdown",
					Path:     journalDir,
					Store:    ws,
					Renderer: markdown.NewRenderer(ws, journalDir),
				}, nil
			},
		},
	}, "blog")
	if err != nil {
		t.Fatalf("NewManager() error: %v", err)
	}
	defer func() { _ = mgr.Close() }()

	srv := NewWithManager(mgr, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))

	// Switch to journal workspace.
	swRec := httptest.NewRecorder()
	srv.ServeHTTP(swRec, httptest.NewRequest(http.MethodPost, "/api/workspaces/active", strings.NewReader(`{"name":"journal"}`)))
	if swRec.Code != http.StatusOK || !strings.Contains(swRec.Body.String(), `"workspaceMode":"markdown"`) {
		t.Fatalf("switch to journal failed: status=%d body=%s", swRec.Code, swRec.Body.String())
	}

	// Create and preview a journal entry via goldmark.
	crRec := httptest.NewRecorder()
	srv.ServeHTTP(crRec, httptest.NewRequest(http.MethodPost, "/api/posts", strings.NewReader(`{"title":"Evening Thoughts"}`)))
	if crRec.Code != http.StatusCreated {
		t.Fatalf("create journal entry failed: status=%d body=%s", crRec.Code, crRec.Body.String())
	}
	var created struct {
		Post workspace.Post `json:"post"`
	}
	_ = json.Unmarshal(crRec.Body.Bytes(), &created)

	prevRec := httptest.NewRecorder()
	srv.ServeHTTP(prevRec, httptest.NewRequest(http.MethodGet, "/api/preview/"+created.Post.Slug, nil))
	if prevRec.Code != http.StatusOK || !strings.Contains(prevRec.Body.String(), "Evening Thoughts") {
		t.Fatalf("journal preview failed: status=%d body=%s", prevRec.Code, prevRec.Body.String())
	}

	// Unknown workspace returns 404.
	badSw := httptest.NewRecorder()
	srv.ServeHTTP(badSw, httptest.NewRequest(http.MethodPost, "/api/workspaces/active", strings.NewReader(`{"name":"nope"}`)))
	if badSw.Code != http.StatusNotFound {
		t.Errorf("unknown workspace status = %d, want 404", badSw.Code)
	}
}

func uploadMultipart(t *testing.T, handler http.Handler, urlPath, filename string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write form content: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, urlPath, &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}
