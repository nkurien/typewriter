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
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/nkurien/typewriter/internal/config"
	"github.com/nkurien/typewriter/internal/hugo"
	"github.com/nkurien/typewriter/internal/markdown"
	"github.com/nkurien/typewriter/internal/server"
	"github.com/nkurien/typewriter/internal/web"
	"github.com/nkurien/typewriter/internal/workspace"
)

const installTarget = "github.com/nkurien/typewriter/cmd/typewriter@latest"

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "typewriter: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "update":
			return runUpdate()
		case "version", "--version", "-v":
			fmt.Println(currentVersion())
			return nil
		}
	}

	var (
		configPath    string
		workspaceName string
		sitePath      string
		modeFlag      string
		portFlag      int
		noOpen        bool
	)

	flag.StringVar(&configPath, "config", "", "path to config file (default ~/.config/typewriter/config.yaml)")
	flag.StringVar(&workspaceName, "workspace", "", "named workspace from config.yaml")
	flag.StringVar(&sitePath, "site", "", "path to workspace directory (overrides config)")
	flag.StringVar(&modeFlag, "mode", "", "workspace mode when using --site: hugo or markdown")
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

	activeCfg, err := cfg.ResolveWorkspace(workspaceName, sitePath, modeFlag)
	if err != nil {
		return err
	}

	specs := buildWorkspaceSpecs(cfg, activeCfg, sitePath != "", logger)

	port := cfg.Port
	if portFlag > 0 {
		port = portFlag
	}

	// Cancel root context cleanly on Ctrl+C (SIGINT) or SIGTERM.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	manager, err := server.NewManager(ctx, specs, activeCfg.Name)
	if err != nil {
		return err
	}
	defer func() {
		logger.Info("shutting down workspaces")
		_ = manager.Close()
	}()

	staticFS, err := web.StaticFS()
	if err != nil {
		return fmt.Errorf("load embedded frontend: %w", err)
	}

	appHandler := server.NewWithManager(manager, staticFS, logger)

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
	fmt.Printf("\n  typewriter is ready at %s\n  workspace: %s (%s) at %s\n  press Ctrl+C to stop\n\n",
		url, activeCfg.Name, activeCfg.Mode, activeCfg.Path)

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

func buildWorkspaceSpecs(cfg config.Config, activeCfg config.WorkspaceConfig, adHocSite bool, logger *slog.Logger) []server.WorkspaceSpec {
	var cfgs []config.WorkspaceConfig
	if adHocSite {
		cfgs = []config.WorkspaceConfig{activeCfg}
	} else {
		cfgs = cfg.Workspaces
	}

	specs := make([]server.WorkspaceSpec, 0, len(cfgs))
	for _, wsCfg := range cfgs {
		wc := wsCfg
		specs = append(specs, server.WorkspaceSpec{
			Name:       wc.Name,
			Mode:       wc.Mode,
			Path:       wc.Path,
			ContentDir: wc.ContentDir,
			URLPrefix:  wc.URLPrefix,
			Start: func(ctx context.Context) (*server.Runtime, error) {
				return startWorkspaceRuntime(ctx, wc, logger)
			},
		})
	}
	return specs
}

func startWorkspaceRuntime(ctx context.Context, wc config.WorkspaceConfig, logger *slog.Logger) (*server.Runtime, error) {
	switch wc.Mode {
	case config.ModeHugo:
		if info, err := os.Stat(wc.Path); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("hugo site directory %q does not exist or is not a directory", wc.Path)
		}
		logger.Info("starting hugo preview server", "workspace", wc.Name, "site", wc.Path)
		hugoSrv, err := hugo.StartWithPrefix(ctx, wc.Path, wc.URLPrefix, logger)
		if err != nil {
			return nil, err
		}
		store := workspace.NewHugoWorkspaceWithOptions(wc.Path, wc.ContentDir, wc.URLPrefix)
		store.SetTemplate(wc.Template)
		return &server.Runtime{
			Name:      wc.Name,
			Mode:      wc.Mode,
			Path:      wc.Path,
			URLPrefix: wc.URLPrefix,
			Store:     store,
			Renderer:  hugoSrv,
			CloseFn:   hugoSrv.Close,
		}, nil

	case config.ModeMarkdown:
		if err := os.MkdirAll(wc.Path, 0o755); err != nil {
			return nil, fmt.Errorf("prepare markdown directory %q: %w", wc.Path, err)
		}
		logger.Info("opening markdown workspace", "workspace", wc.Name, "path", wc.Path)
		store := workspace.NewMarkdownWorkspaceWithTemplate(wc.Path, wc.Template)
		renderer := markdown.NewRenderer(store, wc.Path)
		return &server.Runtime{
			Name:     wc.Name,
			Mode:     wc.Mode,
			Path:     wc.Path,
			Store:    store,
			Renderer: renderer,
			CloseFn:  renderer.Close,
		}, nil

	default:
		return nil, fmt.Errorf("unsupported workspace mode %q (supported: hugo, markdown)", wc.Mode)
	}
}

func runUpdate() error {
	goBin, err := exec.LookPath("go")
	if err != nil {
		return fmt.Errorf("go binary not found on PATH: %w", err)
	}

	fmt.Printf("Updating typewriter (%s)...\n", installTarget)
	cmd := exec.Command(goBin, "install", installTarget)
	cmd.Env = withEnvOverride(os.Environ(), "GOPROXY", "direct")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("update failed: %w", err)
	}

	fmt.Println("typewriter updated. Restart any running instance to use the new version.")
	return nil
}

func withEnvOverride(environ []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(environ)+1)
	for _, entry := range environ {
		if !strings.HasPrefix(entry, prefix) {
			out = append(out, entry)
		}
	}
	return append(out, prefix+value)
}

func currentVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "typewriter (unknown version)"
	}
	ver := info.Main.Version
	var rev string
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" && len(setting.Value) >= 7 {
			rev = setting.Value[:7]
			break
		}
	}
	if ver == "" || ver == "(devel)" {
		if rev != "" {
			return fmt.Sprintf("typewriter dev (%s)", rev)
		}
		return "typewriter dev"
	}
	if rev != "" {
		return fmt.Sprintf("typewriter %s (%s)", ver, rev)
	}
	return fmt.Sprintf("typewriter %s", ver)
}

func openBrowser(targetURL string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", targetURL)
	case "linux":
		cmd = exec.Command("xdg-open", targetURL)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", targetURL)
	default:
		return
	}
	_ = cmd.Start()
}
