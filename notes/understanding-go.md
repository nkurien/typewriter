# Understanding Go through `typewriter`

This guide walks through the Go idioms and design patterns used in `typewriter`, ordered by how to read the codebase.

---

## 1. Repository layout (`cmd/` and `internal/`)

Go projects follow a standard package layout:

```text
typewriter/
├── go.mod                   # Module path and dependencies (similar to package.json)
├── go.sum                   # Checksums for exact dependency versions
├── cmd/typewriter/main.go   # Entrypoint for the `typewriter` CLI binary
└── internal/                # Private packages only importable inside this module
    ├── config/              # YAML config loading and workspace resolution
    ├── preview/             # Shared Preview struct returned by any renderer
    ├── workspace/           # Workspace interface + Hugo and Markdown file stores
    ├── hugo/                # Supervised `hugo server` subprocess and HTML extraction
    ├── markdown/            # Offline goldmark (GFM) renderer for Markdown journals
    ├── server/              # HTTP JSON API, workspace manager, and asset uploads
    └── web/                 # Frontend files embedded directly into the binary
```

- **`internal/` is enforced by the Go compiler**, not just a convention: code outside this module cannot import anything under `internal/`.
- **`cmd/<binary-name>/main.go`** determines the compiled binary's name. Running `go install ./cmd/typewriter` installs `~/go/bin/typewriter`.
- **Capitalisation controls visibility:** names starting with an uppercase letter (`Load`, `HugoWorkspace`, `Post`) are exported (public to other packages). Lowercase names (`applyDefaults`, `findFreePort`) are package-private.

---

## 2. Structs, tags, and methods (`internal/config/config.go`)

Start by reading `internal/config/config.go` and `internal/config/config_test.go`.

### Struct tags
Go uses short metadata strings called **struct tags** on struct fields instead of decorators:

```go
type WorkspaceConfig struct {
    Name string `yaml:"name"`
    Mode string `yaml:"mode"`
    Path string `yaml:"path"`
}
```

The YAML library reads `yaml:"..."` to map YAML keys to Go fields, and `encoding/json` reads `json:"..."` in `internal/workspace/workspace.go`.

### Methods and receivers
Go does not have classes. You attach methods to a type with a **receiver**:

```go
func (c Config) ResolveWorkspace(name, siteOverride, modeOverride string) (WorkspaceConfig, error)
```

- **Value receiver `(c Config)`:** receives a copy of `Config`. Good for small, read-only structs.
- **Pointer receiver `(w *HugoWorkspace)`:** receives a pointer so the method can mutate state or avoid copying structs that hold mutexes or channels (such as `*hugo.Server` or `*server.Manager`).

### Error checking with `errors.Is`
Go has no exceptions. Functions return `(value, error)` as their final return value. Instead of matching error strings, Go uses `errors.Is` to match sentinel errors even after wrapping:

```go
data, err := os.ReadFile(path)
if err != nil {
    if errors.Is(err, os.ErrNotExist) {
        return DefaultConfig(), nil
    }
    return Config{}, fmt.Errorf("read config %q: %w", path, err)
}
```

`%w` wraps the original error so callers higher up the stack can still inspect it with `errors.Is`.

---

## 3. Small interfaces and decoupling (`internal/workspace/` and `internal/server/`)

Read `internal/workspace/workspace.go`, `internal/preview/preview.go`, and `internal/server/server.go`.

### Implicit interfaces
In Go, a type satisfies an interface **implicitly** without an `implements` keyword. Because both `*HugoWorkspace` and `*MarkdownWorkspace` implement `List`, `Get`, `Create`, `Save`, and `Delete`, both satisfy `workspace.Workspace`.

Optional capabilities work the same way: `AssetStore` (`SaveAsset`) is a separate small interface checked via a type assertion (`assetStore, ok := rt.Store.(workspace.AssetStore)`).

### "Accept interfaces, return structs"
Notice two design choices:

1. `internal/workspace` defines `Workspace` so Hugo posts and Markdown journal folders share the same storage contract.
2. `internal/server` defines its own small `Renderer` interface right beside the HTTP handlers:

```go
type Renderer interface {
    BuildGeneration() uint64
    Render(ctx context.Context, urlSlug string, waitAfterGen uint64) (preview.Preview, error)
    ProxyHandler() http.Handler
}
```

Because `internal/server` depends only on `Renderer` (and shared `preview.Preview`), neither `internal/server` nor `internal/markdown` has to import `internal/hugo`:
- Unit tests in `internal/server/server_test.go` pass a 20-line `fakeRenderer` with no Hugo subprocess or mocking library.
- Adding the `goldmark` renderer required zero changes to the HTTP preview route.

### Sentinel errors across layers
`internal/workspace/workspace.go` defines package-level sentinel errors:

```go
var (
    ErrNotFound           = errors.New("post not found")
    ErrInvalidSlug        = errors.New("invalid post slug")
    ErrInvalidFrontmatter = errors.New("invalid YAML frontmatter")
    ErrUnsupportedAsset   = errors.New("unsupported image file type")
)
```

In `internal/server/server.go`, `writeDomainError` maps them directly to HTTP status codes (`404`, `400`, `500`) using `errors.Is`.

---

## 4. AST-preserving YAML and atomic writes (`internal/workspace/`)

Read `internal/workspace/frontmatter.go` and `internal/workspace/hugo.go`.

### Why `yaml.Node` instead of a plain struct?
Unmarshaling YAML frontmatter into a plain struct and marshaling it back drops unknown fields (such as `ShowToc`, `cover`, or `aliases`) and strips comments. Parsing into `yaml.Node` exposes the YAML syntax tree so we can update `title`, `date`, `draft`, `tags`, and `description` in place while keeping everything else untouched.

### Atomic writes (`writeFileAtomic`)
Because `hugo server` watches your posts folder continuously, writing straight over a file with `os.WriteFile` can let Hugo read a partially written file. `writeFileAtomic` writes to a hidden temp file in the same directory (`.typewriter-*.tmp`), calls `Sync()`, closes it, and calls `os.Rename`, which is atomic on macOS and Linux.

### Injectable clock for deterministic tests
`HugoWorkspace` and `MarkdownWorkspace` store `now func() time.Time` (defaulting to `time.Now`). Tests override `ws.now` with a fixed timestamp so date and filename assertions never flake around midnight.

---

## 5. Concurrency and subprocess supervision (`internal/hugo/server.go` and `internal/server/manager.go`)

Read `internal/hugo/server.go` and `internal/server/manager.go`.

### Goroutines and `context.Context`
Starting concurrent work in Go is `go someFunc()`. In `hugo.Start`, three goroutines run alongside the main server:
1. Reading Hugo's `stdout` pipe
2. Reading Hugo's `stderr` pipe
3. Waiting for `cmd.Wait()` and closing `doneCh` when Hugo exits

`context.Context` is passed as the first argument (`ctx context.Context`) through every blocking call so cancellation (`Ctrl+C` or a closed HTTP request) propagates down automatically.

### Broadcast channel + `sync.Mutex` (`buildNotify`)
When you save a post, `hugo server` rebuilds asynchronously (around 10 to 30 ms). To avoid returning a stale preview, `Server` tracks a `buildGen` counter guarded by a `sync.Mutex` and a `buildNotify` channel:

```go
func (s *Server) bumpBuildGen() {
    s.buildMu.Lock()
    s.buildGen++
    close(s.buildNotify)             // wakes up all waiting goroutines at once
    s.buildNotify = make(chan struct{})
    s.buildMu.Unlock()
}
```

Closing a Go channel unblocks every goroutine waiting in `select { case <-ch: ... }` immediately with no polling loop.

### `sync.Once`, `sync.RWMutex`, and process groups
- `s.closeOnce.Do(...)` makes `Close()` safe to call more than once.
- `Manager` uses `sync.RWMutex` so concurrent reads (`Active()`, `Info()`) do not block each other, and starts Hugo outside the lock so boot time does not stall unrelated requests.
- `cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}` puts Hugo in its own process group so `syscall.Kill(-pid, syscall.SIGTERM)` terminates Hugo and any child processes cleanly.

---

## 6. Standard library HTTP and `//go:embed` (`internal/server/` and `internal/web/`)

Read `internal/server/server.go`, `internal/server/server_test.go`, and `internal/web/embed.go`.

- **No web framework:** Go 1.22+ supports HTTP methods and path parameters directly in `net/http`:
  ```go
  s.mux.HandleFunc("GET /api/posts/{slug}", s.handleGetPost)
  ```
  Inside the handler, `r.PathValue("slug")` reads `{slug}`.
- **`//go:embed static/*`:** compiles every file in `internal/web/static/` directly into the binary as an `embed.FS`, so `typewriter` runs from any directory offline.
- **`httptest.NewRecorder` + `fstest.MapFS`:** tests call `srv.ServeHTTP(rec, req)` in memory with no listening ports.

---

## 7. Entrypoint and graceful shutdown (`cmd/typewriter/main.go`)

Read `cmd/typewriter/main.go`.

- **`main()` delegates to `run() error`:** calling `os.Exit(1)` skips deferred calls. Keeping `main()` minimal and putting setup in `run() error` ensures every `defer` (such as stopping Hugo) runs before exit.
- **`defer` runs in LIFO order** (last deferred, first executed) when the surrounding function returns, which keeps resource setup and teardown next to each other.
- **`signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)`** turns `Ctrl+C` into normal context cancellation so `httpSrv.Shutdown(...)` finishes active requests and `defer manager.Close()` stops Hugo cleanly.

---

## 8. Cross-platform builds, shared renderers, and two-speed rendering

A few additional patterns from the v3 and live-preview work are worth knowing:

### Conditional compilation with build tags (`internal/hugo/proc_*.go`)
Go does not have `#ifdef` preprocessor macros. Instead, OS-specific code lives in separate files with a build tag on line 1:
- `internal/hugo/proc_unix.go` starts with `//go:build unix` and uses `syscall.SysProcAttr{Setpgid: true}` plus `syscall.Kill(-pid, ...)`.
- `internal/hugo/proc_windows.go` starts with `//go:build windows` and defines the exact same two functions (`configureProcessGroup`, `terminateProcessGroup`) using `cmd.Process.Kill()`.

The Go compiler picks the right file for the target OS automatically, which also lets you verify Windows builds from macOS in one command:

```sh
GOOS=windows GOARCH=amd64 go build ./cmd/typewriter
```

### Safe concurrent reuse across HTTP goroutines (`internal/markdown/renderer.go`)
Go's `net/http` server runs every incoming HTTP request in its own goroutine. Immutable or stateless objects like `sharedGoldmark` can be initialised once at package level and safely called from many concurrent requests, avoiding repeated parser setup on every keystroke.

### Testing concurrent races (`internal/server/manager_test.go`)
In `TestManagerConcurrentActivateCleansUpDuplicateRuntimes`, 8 goroutines call `mgr.Activate(ctx, "lazy")` at the same time using `sync.WaitGroup`, while `atomic.Int32` counters track how many runtimes were started and closed. Running that test under `go test -race` verifies both memory safety and that any losing racer cleans up its duplicate runtime with no leaked processes.

### Two-speed preview and version guards (`POST /api/preview/live`)
Writing to disk on every keystroke makes Hugo's filesystem watcher (`fsnotify`) rebuild repeatedly and introduces 200 to 400 ms of lag. Splitting previewing into two paths fixes this:
1. **Fast path (~35 ms throttle, zero disk I/O):** `POST /api/preview/live` renders the in-memory Markdown body with `goldmark` (the same Markdown engine Hugo uses internally) and patches `.post-content` inside the already-loaded PaperMod frame.
2. **Authoritative path (~550 ms pause):** `PUT /api/posts/{slug}` writes atomically to disk once you pause, then Hugo rebuilds and reconciles shortcodes, syntax highlighting, and metadata.

Whenever a fast path and a slow async path update the same UI, an older slow response can arrive after newer keystrokes. Tracking a monotonic `editVersion` counter on the client and discarding any Hugo response whose `savedVersion !== editVersion` prevents the preview from ever jumping backwards.

### Health checks and safe reconnect (`GET /api/health`)
Local web tools can easily lose their backend if you close the terminal window. A 3-line `GET /api/health` endpoint paired with a visibility-aware browser heartbeat detects disconnects within seconds, keeps `dirty = true` on failed saves (so `beforeunload` still protects your draft), and automatically flushes unsaved edits the moment `typewriter` starts again.

---

## 9. Daily Go commands

```sh
make check          # gofmt check, go vet, golangci-lint, and tests with -race
make test           # verbose unit and integration tests
make test-race      # race detector and statement coverage per package
make fmt            # format all Go files with gofmt
make install        # rebuild and install ~/go/bin/typewriter
```

Useful habits when writing Go:
- Run **`go test -race ./...`** whenever your code uses goroutines; the race detector catches concurrent memory access bugs early.
- Run **`gofmt`** (or format-on-save) to keep standard Go formatting everywhere.
- Use **table-driven tests** (see `TestSlugify` in `internal/workspace/hugo_test.go`) when checking several input/output pairs against the same function.
