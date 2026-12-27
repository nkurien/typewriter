# typewriter

A lightweight, calm, offline-first local Markdown writing room in Go that live-renders your Hugo blog (PaperMod) — and local Markdown journals — while you type.

## Highlights

- **Single self-contained Go binary** with the entire frontend embedded via `//go:embed` (zero runtime Node dependency, 100% offline).
- **Zero-flicker live Hugo preview** — supervises `hugo server -D --renderToMemory`, extracts `<article class="post-single">` and your exact PaperMod stylesheets, and DOM-morphs updates in place without resetting scroll position.
- **AST-preserving YAML frontmatter** — edit Title, Description, Date, Tags, and Draft/Published in quiet borderless fields while preserving unknown YAML keys, comments, and formatting verbatim.
- **Supports flat posts & page bundles** — edits both `content/posts/slug.md` and `content/posts/slug/index.md` with immutable slugs and atomic file writes.
- **Calm, distraction-free UI** — Focus Mode (`⌘⇧P`), collapsible posts drawer (`⌘\`), centre-line scrolling (`⌘⇧T`), synced light/dark theme (`⌘⇧D`), subtle Markdown helpers, and ready for Safari/Chrome **Add to Dock**.

## Install & Run

Requires Go `1.22+` and [Hugo](https://gohugo.io/) installed locally (for `mode: hugo` workspaces).

```sh
go install github.com/nkurien/typewriter/cmd/typewriter@latest
```

Or from a local clone:

```sh
make install
```

Make sure Go's bin directory is on your `PATH` (add to `~/.zshrc`):

```sh
export PATH="$HOME/go/bin:$PATH"
```

Then run from any directory:

```sh
typewriter
```

By default, `typewriter` listens on `http://127.0.0.1:3030`, opens your browser, and stops cleanly (along with Hugo) on `Ctrl+C`.

### CLI flags

- `--site /path/to/hugo-site` — open a specific directory directly (overrides config)
- `--mode hugo|markdown` — workspace mode when using `--site` (default `hugo`)
- `--workspace name` — select a named workspace from config
- `--port 3030` — local HTTP port
- `--no-open` — start the server without opening a browser tab
- `--config /path/to/config.yaml` — custom config file path

### Config (`~/.config/typewriter/config.yaml`)

If no config file exists yet, `typewriter` defaults to a `blog` (`mode: hugo`) workspace at `~/desktop/personal-website`. To configure multiple workspaces:

```yaml
default_workspace: blog
port: 3030
workspaces:
  - name: blog
    mode: hugo
    path: ~/desktop/personal-website
  - name: journal
    mode: markdown
    path: ~/Documents/journal
```

### Standalone macOS app

Open `http://127.0.0.1:3030` in Safari (**File → Add to Dock…**) or Chrome (**Cast, Save, and Share → Create Shortcut…**).

## Shortcuts

| Shortcut | Action |
| --- | --- |
| `⌘ \` | Toggle posts drawer |
| `⌘ ⇧ P` | Focus Mode (hide preview) |
| `⌘ ⇧ T` | Toggle centre-line (typewriter) scrolling |
| `⌘ ⇧ M` | Toggle raw YAML frontmatter |
| `⌘ ⇧ D` | Switch light / dark theme |
| `⌘ S` | Save immediately |
| `⌘ B` / `⌘ I` / `⌘ K` / `⌘ E` | Bold, italic, link, inline code |

## Development & Learning Go

```sh
make check      # gofmt check + go vet + golangci-lint + race-detector tests
make test       # verbose unit & integration tests
make test-race  # tests with Go's data-race detector + coverage
make install    # build and install ~/go/bin/typewriter
```

New to Go? See [notes/understanding-go.md](notes/understanding-go.md) for a guided walkthrough of the Go idioms and patterns used across this repo.

## Project layout

- `cmd/typewriter/main.go` — CLI flags, config loading, browser launch, graceful shutdown
- `internal/config/` — YAML config loader and workspace resolver
- `internal/workspace/` — `Workspace` interface, Hugo & Markdown stores, AST YAML frontmatter engine
- `internal/hugo/` — supervised `hugo server -D` lifecycle, rebuild watcher, HTML extractor, asset proxy
- `internal/server/` — `net/http` JSON API, asset uploads, and embedded UI serving
- `internal/web/` — `//go:embed` frontend assets (HTML, CSS, vanilla JS, DOM morpher)
- `notes/` — Go learning notes walking through the codebase
