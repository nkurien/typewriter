# Understanding Go through `typewriter`

This guide walks through the core Go idioms and design patterns used in `typewriter`, in the best order to read the codebase. Every concept links directly to real code in this repo.

---

## 1. Repository layout (`cmd/` and `internal/`)

Go projects follow a strong convention for package layout:

```text
typewriter/
├── go.mod                   # Module name & dependencies (like package.json)
├── go.sum                   # Cryptographic hashes of exact dependency versions
├── cmd/typewriter/main.go   # Entrypoint for the `typewriter` CLI binary
└── internal/                # Private packages only importable inside this module
    ├── config/              # YAML config loading & workspace resolution
    ├── workspace/           # Post storage interface + Hugo file/frontmatter store
    ├── hugo/                # Supervised `hugo server` subprocess & HTML extraction
    ├── server/              # HTTP JSON API & reverse proxy
    └── web/                 # Frontend files embedded directly into the binary
```

- **`internal/` is enforced by the Go compiler**, not just a naming convention: code outside this module cannot import anything under `internal/`.
- **`cmd/<binary-name>/main.go`** determines the compiled binary's name. Running `go install ./cmd/typewriter` builds `~/go/bin/typewriter`.
- **Capitalisation controls visibility:** identifiers starting with an uppercase letter (`Load`, `HugoWorkspace`, `Post`) are exported (public to other packages). Lowercase identifiers (`applyDefaults`, `findFreePort`) are unexported (private to their package).

---

## 2. Structs, tags, and methods (`internal/config/config.go`)

Start by reading `internal/config/config.go` and `internal/config/config_test.go`.

### Struct tags
Go doesn't use decorators or reflection frameworks; instead, fields carry short string metadata called **struct tags**:

```go
type WorkspaceConfig struct {
    Name string `yaml:"name"`
    Mode string `yaml:"mode"`
    Path string `yaml:"path"`
}
```

The YAML library reads `yaml:"..."` to map YAML keys to Go struct fields (and `encoding/json` reads `json:"..."` in `internal/workspace/workspace.go`).

### Methods & receivers
Go doesn't have classes. You attach methods to a type with a **receiver**:

```go
func (c Config) ResolveWorkspace(name, siteOverride string) (WorkspaceConfig, error)
```

- **Value receiver `(c Config)`:** receives a copy of `Config`. Use this for small, read-only structs.
- **Pointer receiver `(w *HugoWorkspace)`:** receives a pointer so the method can mutate state or avoid copying structs that hold mutexes/channels (like `*hugo.Server`).

### Error checking with `errors.Is`
Go has no exceptions. Functions return `(value, error)` as their final return value. Rather than inspecting error strings, Go uses `errors.Is` to match sentinel errors cleanly even when wrapped:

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

## 3. Small interfaces & decoupling (`internal/workspace/` & `internal/server/`)

Read `internal/workspace/workspace.go` and `internal/server/server.go`.

### Implicit interfaces
In Go, a type satisfies an interface **implicitly** — there is no `implements` keyword. If `*HugoWorkspace` has `List`, `Get`, `Create`, `Save`, and `Delete` with matching signatures, it automatically satisfies `workspace.Workspace`.

### "Accept interfaces, return structs"
Notice two deliberate design choices:

1. `internal/workspace` defines `Workspace` so v1 (`HugoWorkspace`) and a future v2 (`MarkdownWorkspace` for a local journal) are interchangeable.
2. `internal/server` defines its **own** tiny `Renderer` interface right next to the HTTP handlers:

```go
type Renderer interface {
    BuildGeneration() uint64
    Render(ctx context.Context, urlSlug string, waitAfterGen uint64) (hugo.Preview, error)
    ProxyHandler() http.Handler
}
```

Because `internal/server` defines what it needs instead of depending directly on `*hugo.Server`:
- Unit tests in `internal/server/server_test.go` pass a tiny 20-line `fakeRenderer` — no real Hugo subprocess or mocking framework needed.
- Swapping in a `goldmark` renderer for v2 won't require changing a single line of HTTP routing code.

### Sentinel errors across layers
`internal/workspace/workspace.go` declares package-level sentinel errors:

```go
var (
    ErrNotFound           = errors.New("post not found")
    ErrInvalidSlug        = errors.New("invalid post slug")
    ErrInvalidFrontmatter = errors.New("invalid YAML frontmatter")
)
```

In `internal/server/server.go`, `writeDomainError` maps them cleanly to HTTP status codes (`404` vs `400` vs `500`) using `errors.Is`.

---

## 4. AST-preserving YAML & atomic file writes (`internal/workspace/`)

Read `internal/workspace/frontmatter.go` and `internal/workspace/hugo.go`.

### Why `yaml.Node` instead of a plain struct?
If you unmarshal YAML frontmatter into a Go struct and marshal it back out, any unknown fields (like `ShowToc`, `cover`, or `aliases`) and comments disappear. Parsing into `yaml.Node` gives us the YAML syntax tree so we can mutate `title`, `date`, `draft`, `tags`, and `description` in place while preserving everything else verbatim.

### Atomic writes (`writeFileAtomic`)
Because `hugo server` watches your posts folder continuously, writing directly with `os.WriteFile` can cause Hugo to read a half-written file. Instead, `writeFileAtomic` writes to a hidden temp file in the same directory (`.typewriter-*.tmp`), flushes to disk (`Sync`), closes it, and calls `os.Rename` — which is atomic on macOS/POSIX.

### Injectable clock for deterministic tests
`HugoWorkspace` stores `now func() time.Time` (defaulting to `time.Now`). In `hugo_test.go`, the test overrides `ws.now` to return a fixed date (`2026-04-15`) so tests never flake at midnight.

---

## 5. Concurrency & subprocess supervision (`internal/hugo/server.go`)

Read `internal/hugo/server.go` and `internal/hugo/extract.go`. This is the most "Go" file in the project.

### Goroutines & `context.Context`
Starting a background task in Go is just `go someFunc()`. In `hugo.Start`, three lightweight goroutines run concurrently:
1. Reading Hugo's `stdout` pipe
2. Reading Hugo's `stderr` pipe
3. Waiting for `cmd.Wait()` and closing `doneCh` when Hugo exits

`context.Context` is threaded as the first parameter (`ctx context.Context`) through every blocking call so cancellation (`Ctrl+C` or HTTP client disconnect) propagates everywhere automatically.

### Broadcast channel + `sync.Mutex` (`buildNotify`)
When you save a post, `hugo server` rebuilds asynchronously (~10–30 ms). To avoid returning a stale preview, `Server` tracks a `buildGen` counter guarded by a `sync.Mutex`, plus a `buildNotify` channel:

```go
func (s *Server) bumpBuildGen() {
    s.buildMu.Lock()
    s.buildGen++
    close(s.buildNotify)             // wakes up ALL waiting goroutines at once
    s.buildNotify = make(chan struct{})
    s.buildMu.Unlock()
}
```

Closing a Go channel broadcasts to every goroutine blocked in `select { case <-ch: ... }` immediately — zero polling, zero wasted CPU.

### `sync.Once` and process groups
- `s.closeOnce.Do(...)` guarantees `Close()` is safe to call multiple times without double-killing or panicking.
- `cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}` puts Hugo in its own OS process group, so `syscall.Kill(-pid, syscall.SIGTERM)` cleanly stops Hugo and any child processes it spawned.

---

## 6. Standard library HTTP & `//go:embed` (`internal/server/` & `internal/web/`)

Read `internal/server/server.go`, `internal/server/server_test.go`, and `internal/web/embed.go`.

- **Zero web framework:** Go 1.22+ added method and path-parameter routing directly to `net/http`:
  ```go
  s.mux.HandleFunc("GET /api/posts/{slug}", s.handleGetPost)
  ```
  Inside the handler, `r.PathValue("slug")` reads `{slug}` directly.
- **`//go:embed static/*`:** The compiler bakes every HTML/CSS/JS file inside `internal/web/static/` directly into the compiled binary as an `embed.FS`. That's why `typewriter` runs from any directory completely offline with no external assets.
- **`httptest.NewRecorder` + `fstest.MapFS`:** Tests invoke `srv.ServeHTTP(rec, req)` directly in memory — fast, isolated, and zero port conflicts.

---

## 7. Entrypoint & graceful shutdown (`cmd/typewriter/main.go`)

Read `cmd/typewriter/main.go`.

- **`main()` delegates to `run() error`:** Calling `os.Exit(1)` directly inside a function skips all `defer` statements. Keeping `main()` tiny and putting all real logic in `run() error` ensures every `defer` (like stopping the Hugo server!) runs reliably before exit.
- **`defer` runs in LIFO order** (last deferred, first executed) when the surrounding function returns — ideal for pairing resource creation with cleanup right next to it.
- **`signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)`** turns `Ctrl+C` into a normal `ctx.Done()` cancellation, letting `httpSrv.Shutdown(...)` finish in-flight requests and `defer hugoSrv.Close()` stop Hugo cleanly.

---

## 8. Daily Go commands to remember

```sh
make check          # Format check + go vet + golangci-lint + tests with -race
make test           # Verbose unit & integration tests
make test-race      # Race detector + statement coverage per package
make fmt            # Auto-format all Go files with gofmt
make install        # Rebuild and install ~/go/bin/typewriter
```

A few Go habits worth keeping as you write more Go:
- Always run **`go test -race ./...`** when your code uses goroutines — Go's built-in race detector catches subtle concurrency bugs immediately.
- Run **`gofmt`** (or format-on-save) — Go has one canonical style across the entire ecosystem.
- Prefer **table-driven tests** (see `TestSlugify` in `internal/workspace/hugo_test.go`) when testing multiple inputs against the same function.
