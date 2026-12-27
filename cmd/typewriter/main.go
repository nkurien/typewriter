package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/nkurien/typewriter/internal/config"
	"github.com/nkurien/typewriter/internal/hugo"
	"github.com/nkurien/typewriter/internal/server"
	"github.com/nkurien/typewriter/internal/web"
	"github.com/nkurien/typewriter/internal/workspace"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "typewriter: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		configPath    string
		workspaceName string
		sitePath      string
		portFlag      int
		noOpen        bool
	)

	flag.StringVar(&configPath, "config", "", "path to config file (default ~/.config/typewriter/config.yaml)")
	flag.StringVar(&workspaceName, "workspace", "", "named workspace from config.yaml")
	flag.StringVar(&sitePath, "site", "", "path to Hugo site directory (overrides config)")
	flag.IntVar(&portFlag, "port", 0, "local HTTP port to listen on (default 3030)")
	flag.BoolVar(&noOpen, "no-open", false, "do not automatically open the browser")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}

	wsCfg, err := cfg.ResolveWorkspace(workspaceName, sitePath)
	if err != nil {
		return err
	}

	if wsCfg.Mode != config.ModeHugo {
		return fmt.Errorf("workspace mode %q is not implemented in v1 (supported: %q)", wsCfg.Mode, config.ModeHugo)
	}

	if info, err := os.Stat(wsCfg.Path); err != nil || !info.IsDir() {
		return fmt.Errorf("site directory %q does not exist or is not a directory", wsCfg.Path)
	}

	port := cfg.Port
	if portFlag > 0 {
		port = portFlag
	}

	// Cancel root context cleanly on Ctrl+C (SIGINT) or SIGTERM.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger.Info("starting hugo preview server", "site", wsCfg.Path)
	hugoSrv, err := hugo.Start(ctx, wsCfg.Path, logger)
	if err != nil {
		return err
	}
	defer func() {
		logger.Info("stopping hugo preview server")
		_ = hugoSrv.Close()
	}()

	staticFS, err := web.StaticFS()
	if err != nil {
		return fmt.Errorf("load embedded frontend: %w", err)
	}

	ws := workspace.NewHugoWorkspace(wsCfg.Path)
	appHandler := server.New(ws, hugoSrv, staticFS, server.AppInfo{
		WorkspaceName: wsCfg.Name,
		WorkspaceMode: wsCfg.Mode,
		SitePath:      wsCfg.Path,
	}, logger)

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w (try --port <other-port>)", addr, err)
	}

	httpSrv := &http.Server{
		Handler:           appHandler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	url := fmt.Sprintf("http://%s", ln.Addr().String())
	fmt.Printf("\n  typewriter is ready at %s\n  writing in %s\n  press Ctrl+C to stop\n\n", url, wsCfg.Path)

	if !noOpen {
		go openBrowser(url)
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		return err
	}
}

func openBrowser(targetURL string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", targetURL)
	case "linux":
		cmd = exec.Command("xdg-open", targetURL)
	default:
		return
	}
	_ = cmd.Start()
}
