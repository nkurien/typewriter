package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/nkurien/typewriter/internal/markdown"
	"github.com/nkurien/typewriter/internal/preview"
	"github.com/nkurien/typewriter/internal/workspace"
)

const maxAssetUploadBytes = 15 << 20 // 15 MiB

// Renderer abstracts post preview rendering and static site asset proxying.
// Defining this interface in the consumer package lets v1 (Hugo) and v2
// (goldmark Markdown) plug into the HTTP server without coupling.
type Renderer interface {
	BuildGeneration() uint64
	Render(ctx context.Context, urlSlug string, waitAfterGen uint64) (preview.Preview, error)
	ProxyHandler() http.Handler
}

// AppInfo surfaces active and configured workspace metadata to the frontend.
type AppInfo struct {
	WorkspaceName string           `json:"workspaceName"`
	WorkspaceMode string           `json:"workspaceMode"`
	SitePath      string           `json:"sitePath"`
	ContentDir    string           `json:"contentDir,omitempty"`
	Workspaces    []WorkspaceEntry `json:"workspaces"`
}

// Server serves typewriter's JSON API, site asset proxy, and embedded UI.
type Server struct {
	manager  *Manager
	staticFS fs.FS
	logger   *slog.Logger
	mux      *http.ServeMux
}

// New constructs a single-workspace Server (used in tests and simple setups).
func New(ws workspace.Workspace, renderer Renderer, staticFS fs.FS, info AppInfo, logger *slog.Logger) *Server {
	name := info.WorkspaceName
	if name == "" {
		name = "default"
	}
	mgr, _ := NewManager(context.Background(), []WorkspaceSpec{
		{
			Name: name,
			Mode: info.WorkspaceMode,
			Path: info.SitePath,
			Start: func(context.Context) (*Runtime, error) {
				return &Runtime{
					Name:     name,
					Mode:     info.WorkspaceMode,
					Path:     info.SitePath,
					Store:    ws,
					Renderer: renderer,
				}, nil
			},
		},
	}, name)
	return NewWithManager(mgr, staticFS, logger)
}

// NewWithManager constructs an HTTP Server backed by a multi-workspace Manager.
func NewWithManager(manager *Manager, staticFS fs.FS, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}

	s := &Server{
		manager:  manager,
		staticFS: staticFS,
		logger:   logger,
		mux:      http.NewServeMux(),
	}
	s.routes()
	return s
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/meta", s.handleMeta)
	s.mux.HandleFunc("POST /api/workspaces/active", s.handleSwitchWorkspace)
	s.mux.HandleFunc("GET /api/posts", s.handleListPosts)
	s.mux.HandleFunc("POST /api/posts", s.handleCreatePost)
	s.mux.HandleFunc("GET /api/posts/{slug}", s.handleGetPost)
	s.mux.HandleFunc("PUT /api/posts/{slug}", s.handleSavePost)
	s.mux.HandleFunc("DELETE /api/posts/{slug}", s.handleDeletePost)
	s.mux.HandleFunc("POST /api/posts/{slug}/assets", s.handleUploadAsset)
	s.mux.HandleFunc("POST /api/preview/live", s.handleLivePreview)
	s.mux.HandleFunc("GET /api/preview/{slug}", s.handlePreviewPost)

	s.mux.Handle("/site/", http.HandlerFunc(s.handleSiteAssets))

	if s.staticFS != nil {
		fileServer := http.FileServerFS(s.staticFS)
		s.mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-cache")
			fileServer.ServeHTTP(w, r)
		}))
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMeta(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.manager.Info())
}

func (s *Server) handleSwitchWorkspace(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON request body")
		return
	}

	info, err := s.manager.Activate(r.Context(), req.Name)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleListPosts(w http.ResponseWriter, r *http.Request) {
	rt := s.manager.Active()
	posts, err := rt.Store.List(r.Context())
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"posts": posts,
	})
}

func (s *Server) handleCreatePost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req struct {
		Title string `json:"title"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON request body")
		return
	}

	rt := s.manager.Active()
	var genBefore uint64
	if rt.Renderer != nil {
		genBefore = rt.Renderer.BuildGeneration()
	}

	post, err := rt.Store.Create(r.Context(), req.Title)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"post":     post,
		"buildGen": genBefore,
	})
}

func (s *Server) handleGetPost(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	rt := s.manager.Active()
	post, err := rt.Store.Get(r.Context(), slug)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, post)
}

func (s *Server) handleSavePost(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)

	var update workspace.PostUpdate
	if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON request body")
		return
	}

	rt := s.manager.Active()
	var genBefore uint64
	if rt.Renderer != nil {
		genBefore = rt.Renderer.BuildGeneration()
	}

	post, err := rt.Store.Save(r.Context(), slug, update)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"post":     post,
		"buildGen": genBefore,
	})
}

func (s *Server) handleDeletePost(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	rt := s.manager.Active()
	if err := rt.Store.Delete(r.Context(), slug); err != nil {
		s.writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleUploadAsset(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	rt := s.manager.Active()

	assetStore, ok := rt.Store.(workspace.AssetStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "active workspace does not support image uploads")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxAssetUploadBytes)
	if err := r.ParseMultipartForm(maxAssetUploadBytes); err != nil {
		writeError(w, http.StatusBadRequest, "failed to parse image upload (max 15 MB)")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing multipart form field \"file\"")
		return
	}
	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(file)
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read uploaded file")
		return
	}
	if len(data) == 0 {
		writeError(w, http.StatusBadRequest, "uploaded image is empty")
		return
	}

	var genBefore uint64
	if rt.Renderer != nil {
		genBefore = rt.Renderer.BuildGeneration()
	}

	saved, err := assetStore.SaveAsset(r.Context(), slug, header.Filename, data)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"asset":    saved,
		"buildGen": genBefore,
	})
}

func (s *Server) handlePreviewPost(w http.ResponseWriter, r *http.Request) {
	rt := s.manager.Active()
	if rt.Renderer == nil {
		writeError(w, http.StatusServiceUnavailable, "preview renderer unavailable")
		return
	}

	slug := r.PathValue("slug")
	post, err := rt.Store.Get(r.Context(), slug)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}

	var afterGen uint64
	if rawAfter := r.URL.Query().Get("after"); rawAfter != "" {
		if parsed, err := strconv.ParseUint(rawAfter, 10, 64); err == nil {
			afterGen = parsed
		}
	}

	result, err := rt.Renderer.Render(r.Context(), post.URLSlug, afterGen)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, result)
}

// handleLivePreview renders unsaved in-memory prose with goldmark so keystrokes
// appear immediately in the preview pane without waiting on disk writes or Hugo.
func (s *Server) handleLivePreview(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
	var req struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		Body        string `json:"body"`
		URLSlug     string `json:"urlSlug"`
		IsBundle    bool   `json:"isBundle"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON request body")
		return
	}

	pagePath := "/"
	rt := s.manager.Active()
	if rt != nil && rt.Mode == "hugo" && req.IsBundle && req.URLSlug != "" {
		prefix := rt.URLPrefix
		if prefix == "" {
			prefix = "/posts"
		}
		prefix = "/" + strings.Trim(prefix, "/")
		pagePath = prefix + "/" + url.PathEscape(req.URLSlug) + "/"
	}

	contentHTML, err := markdown.RenderBodyHTML(req.Body, pagePath, markdown.AssetPrefix)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"title":       req.Title,
		"description": req.Description,
		"contentHtml": contentHTML,
	})
}

func (s *Server) handleSiteAssets(w http.ResponseWriter, r *http.Request) {
	rt := s.manager.Active()
	if rt == nil || rt.Renderer == nil || rt.Renderer.ProxyHandler() == nil {
		http.NotFound(w, r)
		return
	}
	rt.Renderer.ProxyHandler().ServeHTTP(w, r)
}

func (s *Server) writeDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, workspace.ErrNotFound), errors.Is(err, preview.ErrNotFound), errors.Is(err, ErrWorkspaceNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, workspace.ErrInvalidSlug), errors.Is(err, workspace.ErrInvalidFrontmatter), errors.Is(err, workspace.ErrUnsupportedAsset):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		s.logger.Error("request failed", "err", err)
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
