package hugo

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/nkurien/typewriter/internal/preview"
)

// AssetPrefix is the URL prefix under which proxied site assets are served.
const AssetPrefix = "/site"

// Server supervises a local `hugo server -D` child process on an ephemeral port,
// tracks live rebuild generations, extracts post preview HTML, and proxies assets.
type Server struct {
	siteDir    string
	urlPrefix  string
	port       int
	baseURL    string
	cmd        *exec.Cmd
	httpClient *http.Client
	proxy      *httputil.ReverseProxy
	logger     *slog.Logger

	doneCh  chan struct{}
	exitMu  sync.Mutex
	exitErr error

	logMu   sync.Mutex
	logTail []string

	buildMu     sync.Mutex
	buildGen    uint64
	buildNotify chan struct{}

	closeOnce sync.Once
}

// Start launches `hugo server -D` against siteDir using the default /posts URL prefix.
func Start(ctx context.Context, siteDir string, logger *slog.Logger) (*Server, error) {
	return StartWithPrefix(ctx, siteDir, "/posts", logger)
}

// StartWithPrefix launches `hugo server -D` against siteDir using urlPrefix
// (e.g. "/posts" or "/blog") when fetching single-post previews.
func StartWithPrefix(ctx context.Context, siteDir, urlPrefix string, logger *slog.Logger) (*Server, error) {
	if logger == nil {
		logger = slog.Default()
	}
	if urlPrefix == "" {
		urlPrefix = "/posts"
	}
	urlPrefix = "/" + strings.Trim(urlPrefix, "/")

	hugoBin, err := exec.LookPath("hugo")
	if err != nil {
		return nil, fmt.Errorf("hugo binary not found on PATH: %w", err)
	}

	port, err := findFreePort()
	if err != nil {
		return nil, fmt.Errorf("allocate ephemeral port for hugo: %w", err)
	}

	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	args := []string{
		"server",
		"-D",
		"-F",
		"--bind", "127.0.0.1",
		"--port", fmt.Sprintf("%d", port),
		"--baseURL", baseURL + "/",
		"--appendPort=false",
		"--disableLiveReload",
		"--noHTTPCache",
		"--renderToMemory",
	}

	if resolved, err := filepath.EvalSymlinks(siteDir); err == nil {
		siteDir = resolved
	}

	cmd := exec.Command(hugoBin, args...)
	cmd.Dir = siteDir
	configureProcessGroup(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("create hugo stdout pipe: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("create hugo stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start hugo server: %w", err)
	}

	targetURL, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("parse hugo base URL: %w", err)
	}
	proxy := httputil.NewSingleHostReverseProxy(targetURL)
	proxy.ModifyResponse = func(resp *http.Response) error {
		resp.Header.Set("Cache-Control", "no-store")
		return nil
	}

	s := &Server{
		siteDir:     siteDir,
		urlPrefix:   urlPrefix,
		port:        port,
		baseURL:     baseURL,
		cmd:         cmd,
		httpClient:  &http.Client{Timeout: 5 * time.Second},
		proxy:       proxy,
		logger:      logger,
		doneCh:      make(chan struct{}),
		buildNotify: make(chan struct{}),
	}

	go s.watchOutput(stdout, "stdout")
	go s.watchOutput(stderr, "stderr")
	go func() {
		err := cmd.Wait()
		s.exitMu.Lock()
		s.exitErr = err
		s.exitMu.Unlock()
		close(s.doneCh)
	}()

	if err := s.waitUntilReady(ctx, 15*time.Second); err != nil {
		_ = s.Close()
		return nil, err
	}

	logger.Info("hugo server ready", "url", baseURL, "site", siteDir)
	return s, nil
}

// BaseURL returns the local address of the supervised Hugo server.
func (s *Server) BaseURL() string {
	return s.baseURL
}

// BuildGeneration returns a monotonically increasing counter bumped whenever
// Hugo logs that a rebuild completed.
func (s *Server) BuildGeneration() uint64 {
	s.buildMu.Lock()
	defer s.buildMu.Unlock()
	return s.buildGen
}

// WaitForRebuild blocks until Hugo completes a rebuild strictly newer than
// afterGen, or until timeout / context cancellation.
func (s *Server) WaitForRebuild(ctx context.Context, afterGen uint64, timeout time.Duration) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	for {
		s.buildMu.Lock()
		if s.buildGen > afterGen {
			s.buildMu.Unlock()
			return
		}
		ch := s.buildNotify
		s.buildMu.Unlock()

		select {
		case <-ch:
			// Loop and re-check buildGen.
		case <-timer.C:
			return
		case <-ctx.Done():
			return
		case <-s.doneCh:
			return
		}
	}
}

// Render fetches the rendered post from Hugo and extracts PaperMod's article HTML.
// When waitAfterGen > 0, it briefly waits for Hugo to finish rebuilding after a save.
func (s *Server) Render(ctx context.Context, urlSlug string, waitAfterGen uint64) (preview.Preview, error) {
	if waitAfterGen > 0 {
		s.WaitForRebuild(ctx, waitAfterGen, 1500*time.Millisecond)
	}

	pagePath := s.urlPrefix + "/" + url.PathEscape(urlSlug) + "/"
	reqURL := s.baseURL + pagePath

	// Newly created posts may take a moment for Hugo's fsnotify watcher to pick up.
	// Retry briefly on 404 before reporting not found.
	deadline := time.Now().Add(900 * time.Millisecond)
	for attempt := 0; ; attempt++ {
		result, status, err := s.fetchAndExtract(ctx, reqURL, pagePath)
		if err == nil {
			return result, nil
		}
		if status != http.StatusNotFound || time.Now().After(deadline) {
			if status == http.StatusNotFound {
				return preview.Preview{}, preview.ErrNotFound
			}
			return preview.Preview{}, err
		}

		gen := s.BuildGeneration()
		wait := 120 * time.Millisecond
		if attempt == 0 {
			s.WaitForRebuild(ctx, gen, 250*time.Millisecond)
			continue
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return preview.Preview{}, ctx.Err()
		}
	}
}

// ProxyHandler returns an http.Handler that proxies /site/* requests to the
// local Hugo server so PaperMod stylesheets, fonts, and post images load offline.
// Freshly uploaded images under static/ are also served straight from disk so
// live previews never hit a 404 while Hugo's watcher is still catching up.
func (s *Server) ProxyHandler() http.Handler {
	return http.StripPrefix(AssetPrefix, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if diskPath, ok := s.resolveLocalImageAsset(r.URL.Path); ok {
			w.Header().Set("Cache-Control", "no-store")
			http.ServeFile(w, r, diskPath)
			return
		}
		s.proxy.ServeHTTP(w, r)
	}))
}

func (s *Server) resolveLocalImageAsset(reqPath string) (string, bool) {
	cleaned := path.Clean("/" + reqPath)
	ext := strings.ToLower(path.Ext(cleaned))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".avif":
	default:
		return "", false
	}

	for _, seg := range strings.Split(cleaned, "/") {
		if strings.HasPrefix(seg, ".") && seg != "" {
			return "", false
		}
	}

	// Check <siteDir>/static/<cleaned> (e.g. /images/posts/slug/screenshot.png).
	rel := strings.TrimPrefix(cleaned, "/")
	staticCandidate := filepath.Join(s.siteDir, "static", filepath.FromSlash(rel))
	if info, err := os.Stat(staticCandidate); err == nil && !info.IsDir() {
		return staticCandidate, true
	}

	// Check page bundle assets under <siteDir>/content/<section>/<slug>/<file>.
	if strings.HasPrefix(cleaned, s.urlPrefix+"/") {
		bundleRel := strings.TrimPrefix(cleaned, "/")
		contentCandidate := filepath.Join(s.siteDir, "content", filepath.FromSlash(bundleRel))
		if info, err := os.Stat(contentCandidate); err == nil && !info.IsDir() {
			return contentCandidate, true
		}
	}

	return "", false
}

// Close gracefully stops the supervised Hugo server and its process group.
func (s *Server) Close() error {
	s.closeOnce.Do(func() {
		if s.cmd == nil || s.cmd.Process == nil {
			return
		}
		terminateProcessGroup(s.cmd, s.doneCh)
	})
	return nil
}

func (s *Server) fetchAndExtract(ctx context.Context, reqURL, pagePath string) (preview.Preview, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return preview.Preview{}, 0, err
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return preview.Preview{}, 0, fmt.Errorf("fetch hugo preview: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, resp.Body)
		return preview.Preview{}, resp.StatusCode, fmt.Errorf("hugo returned status %d for %s", resp.StatusCode, pagePath)
	}

	result, err := ExtractPreview(resp.Body, pagePath, s.baseURL, AssetPrefix)
	if err != nil {
		return preview.Preview{}, resp.StatusCode, err
	}
	return result, resp.StatusCode, nil
}

func (s *Server) waitUntilReady(ctx context.Context, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(60 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-s.doneCh:
			return fmt.Errorf("hugo exited unexpectedly: %s", s.recentLogs())
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if time.Now().After(deadline) {
				return fmt.Errorf("timed out waiting for hugo server (%s): %s", s.baseURL, s.recentLogs())
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/", nil)
			if err != nil {
				return fmt.Errorf("create hugo readiness request: %w", err)
			}
			resp, err := s.httpClient.Do(req)
			if err == nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				if resp.StatusCode < 500 {
					return nil
				}
			}
		}
	}
}

func (s *Server) watchOutput(r io.Reader, stream string) {
	scanner := bufio.NewScanner(r)
	// Raise max token size in case Hugo prints a long error line.
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)

	for scanner.Scan() {
		line := scanner.Text()
		s.appendLog(line)

		if stream == "stderr" && strings.Contains(line, "ERROR") {
			s.logger.Warn("hugo", "msg", line)
		}

		// Hugo prints "Total in X ms" (older) or "Built in X ms" / "Rebuilt in X ms" (0.140+)
		// after initial build and every incremental rebuild.
		if strings.Contains(line, "Total in ") ||
			strings.Contains(line, "Built in ") ||
			strings.Contains(line, "Rebuilt in ") ||
			strings.Contains(line, "Web Server is available") {
			s.bumpBuildGen()
		}
	}
}

func (s *Server) bumpBuildGen() {
	s.buildMu.Lock()
	s.buildGen++
	close(s.buildNotify)
	s.buildNotify = make(chan struct{})
	s.buildMu.Unlock()
}

func (s *Server) appendLog(line string) {
	const maxLines = 30
	s.logMu.Lock()
	defer s.logMu.Unlock()
	s.logTail = append(s.logTail, line)
	if len(s.logTail) > maxLines {
		s.logTail = s.logTail[len(s.logTail)-maxLines:]
	}
}

func (s *Server) recentLogs() string {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	if len(s.logTail) == 0 {
		return "(no output)"
	}
	return strings.Join(s.logTail, "\n")
}

func findFreePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().(*net.TCPAddr).Port, nil
}
