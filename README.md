# typewriter

A lightweight, calm, offline-first local Markdown writing room in Go that live-renders your Hugo blog (PaperMod) while you type.

## Install & Run

```sh
go install ./cmd/typewriter
typewriter
```

By default, `typewriter` starts on `http://127.0.0.1:3030`, supervises a local `hugo server -D` against `/Users/nathan/desktop/personal-website`, and opens your browser automatically. Press `Ctrl+C` to stop both cleanly.

### CLI flags

- `--site /path/to/hugo-site` — open a specific Hugo site directory (overrides config)
- `--workspace name` — select a named workspace from config
- `--port 3030` — change the local HTTP port
- `--no-open` — start the server without opening a browser tab
- `--config /path/to/config.yaml` — custom config file path

### Optional config (`~/.config/typewriter/config.yaml`)

```yaml
default_workspace: blog
port: 3030
workspaces:
  - name: blog
    mode: hugo
    path: ~/desktop/personal-website
```

### Use as a standalone macOS app

Open `http://127.0.0.1:3030` in Safari (**File → Add to Dock…**) or Chrome (**More Tools → Create Shortcut…**).

## Shortcuts

- `⌘ \` — toggle posts drawer
- `⌘ ⇧ P` — Focus Mode (hide preview)
- `⌘ ⇧ T` — toggle centre-line (typewriter) scrolling
- `⌘ ⇧ M` — toggle raw YAML frontmatter
- `⌘ ⇧ D` — toggle light / dark theme (synced with PaperMod preview)
- `⌘ S` — save immediately
- `⌘ B` / `⌘ I` / `⌘ K` / `⌘ E` — bold, italic, link, inline code

## Project layout

- `cmd/typewriter/main.go` — CLI flags, config, browser launch, graceful shutdown
- `internal/config/` — YAML config loader and workspace resolver
- `internal/workspace/` — `Workspace` interface, Hugo post store (flat files + page bundles), AST-preserving YAML frontmatter engine
- `internal/hugo/` — supervised `hugo server -D` process lifecycle, rebuild watcher, HTML extractor, and asset proxy
- `internal/server/` — `net/http` JSON API and embedded asset serving
- `internal/web/` — `//go:embed` frontend assets (HTML, CSS, vanilla JS, DOM morpher)
