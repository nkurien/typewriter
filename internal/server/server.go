package server

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/nkurien/typewriter/internal/hugo"
	"github.com/nkurien/typewriter/internal/workspace"
)

// Renderer abstracts post preview rendering and static site asset proxying.
// Defining this interface in the consumer package lets v1 (Hugo) and a future
// v2 (goldmark) plug into the HTTP server without coupling.
type Renderer interface {
	BuildGeneration() uint64
	Render(ctx context.Context, urlSlug string, waitAfterGen uint64) (hugo.Preview, error)
	ProxyHandler() http.Handler
}

// AppInfo surfaces active workspace metadata to the frontend.
type AppInfo struct {
	WorkspaceName string `json:"workspaceName"`
	WorkspaceMode string `json:"workspaceMode"`
	SitePath      string `json:"sitePath"`
}

// Server serves typewriter's JSON API, Hugo asset proxy, and embedded UI.
type Server struct {
	ws       workspace.Workspace
	renderer Renderer
	staticFS fs.FS
	info     AppInfo
	logger   *slog.Logger
	mux      *http.ServeMux
}

// New constructs the HTTP handler wiring workspace storage, preview rendering,
// and embedded static assets together.
func New(ws workspace.Workspace, renderer Renderer, staticFS fs.FS, info AppInfo, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}

	s := &Server{
		ws:       ws,
		renderer: renderer,
		staticFS: staticFS,
		info:     info,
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
	s.mux.HandleFunc("GET /api/meta", s.handleMeta)
	s.mux.HandleFunc("GET /api/posts", s.handleListPosts)
	s.mux.HandleFunc("POST /api/posts", s.handleCreatePost)
	s.mux.HandleFunc("GET /api/posts/{slug}", s.handleGetPost)
	s.mux.HandleFunc("PUT /api/posts/{slug}", s.handleSavePost)
	s.mux.HandleFunc("DELETE /api/posts/{slug}", s.handleDeletePost)
	s.mux.HandleFunc("GET /api/preview/{slug}", s.handlePreviewPost)

	if s.renderer != nil && s.renderer.ProxyHandler() != nil {
		s.mux.Handle("/hugo/", s.renderer.ProxyHandler())
	}

	if s.staticFS != nil {
		fileServer := http.FileServerFS(s.staticFS)
		s.mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-cache")
			fileServer.ServeHTTP(w, r)
		}))
	}
}

func (s *Server) handleMeta(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.info)
}

func (s *Server) handleListPosts(w http.ResponseWriter, r *http.Request) {
	posts, err := s.ws.List(r.Context())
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

	var genBefore uint64
	if s.renderer != nil {
		genBefore = s.renderer.BuildGeneration()
	}

	post, err := s.ws.Create(r.Context(), req.Title)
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
	post, err := s.ws.Get(r.Context(), slug)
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

	var genBefore uint64
	if s.renderer != nil {
		genBefore = s.renderer.BuildGeneration()
	}

	post, err := s.ws.Save(r.Context(), slug, update)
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
	if err := s.ws.Delete(r.Context(), slug); err != nil {
		s.writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePreviewPost(w http.ResponseWriter, r *http.Request) {
	if s.renderer == nil {
		writeError(w, http.StatusServiceUnavailable, "preview renderer unavailable")
		return
	}

	slug := r.PathValue("slug")
	post, err := s.ws.Get(r.Context(), slug)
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

	preview, err := s.renderer.Render(r.Context(), post.URLSlug, afterGen)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) writeDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, workspace.ErrNotFound), errors.Is(err, hugo.ErrPreviewNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, workspace.ErrInvalidSlug), errors.Is(err, workspace.ErrInvalidFrontmatter):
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
