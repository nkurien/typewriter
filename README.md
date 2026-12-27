# typewriter

An offline-first local Markdown editor written in Go. It live-renders Hugo sites (built around PaperMod) and local Markdown journals while you type.

## Features

- **Single binary, works offline**: Go embeds the entire frontend with `//go:embed`. There is no runtime Node or build step, and no CDN scripts or remote fonts.
- **Live Hugo preview without flicker**: runs `hugo server -D --renderToMemory` in the background, fetches the rendered post, extracts `<article class="post-single">` and PaperMod stylesheets, and DOM-morphs the preview pane in place so scroll position stays put.
- **Structured YAML frontmatter**: edit `title`, `description`, `date`, `tags`, and `draft` directly at the top of the document, or toggle raw YAML (`⌘⇧M`). Uses `gopkg.in/yaml.v3`'s AST (`yaml.Node`) so unknown frontmatter keys and comments are kept intact.
- **Flat files and page bundles**: opens and saves both `content/posts/<slug>.md` and `content/posts/<slug>/index.md` with immutable slugs and atomic file writes.
- **Markdown journal mode**: point a workspace at any local folder (`mode: markdown`) to write dated Markdown entries (`YYYY-MM-DD-slug.md`) rendered offline with `goldmark` (GFM + smart typography).
- **Multiple workspaces**: switch between configured Hugo sites and Markdown journals from the sidebar without restarting the server.
- **Image uploads**: drag and drop images onto the editor, paste screenshots with `⌘V`, or use the toolbar picker.
- **Distraction-free layout**: collapsible posts drawer (`⌘\`), Focus Mode (`⌘⇧P`), centre-line scrolling (`⌘⇧T`), and synced light/dark mode (`⌘⇧D`).

## Requirements

- Go 1.22+
- [Hugo](https://gohugo.io/) installed on `PATH` (only required for `mode: hugo` workspaces)

## Install

```sh
go install github.com/nkurien/typewriter/cmd/typewriter@latest
```

Or from a local clone:

```sh
make install
```

Make sure Go's bin directory is on your `PATH` (for example in `~/.zshrc`):

```sh
export PATH="$HOME/go/bin:$PATH"
```

## Usage

Run from any directory:

```sh
typewriter
```

By default, `typewriter` listens on `http://127.0.0.1:3030`, opens your browser, and stops cleanly (along with any child `hugo` process) on `Ctrl+C`.

To open a local Markdown folder directly without editing config:

```sh
typewriter --mode markdown --site ~/Documents/journal
```

### CLI flags

| Flag | Description |
| --- | --- |
| `--site <path>` | Open a specific directory directly (overrides config) |
| `--mode hugo\|markdown` | Workspace mode when using `--site` (default `hugo`) |
| `--workspace <name>` | Select a named workspace from `config.yaml` |
| `--port <port>` | Local HTTP port (default `3030`) |
| `--no-open` | Start the server without opening a browser tab |
| `--config <path>` | Path to config file (default `~/.config/typewriter/config.yaml`) |

### Standalone macOS app

Open `http://127.0.0.1:3030` in Safari (**File -> Add to Dock...**) or Chrome (**Cast, Save, and Share -> Create Shortcut...**).

## Configuration

Create `~/.config/typewriter/config.yaml` to configure one or more workspaces:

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

When multiple workspaces are configured, a switcher appears at the top of the posts drawer (`⌘\`). Hugo workspaces start lazily the first time you activate them and stay warm when switching back and forth.

### Where uploaded images are saved

Supported formats: `.png`, `.jpg`, `.jpeg`, `.gif`, `.webp`, `.svg`, `.avif` (max 15 MB).

- **Hugo flat post** (`content/posts/<slug>.md`): saved to `static/images/posts/<slug>/<file>`, inserted as `![alt](/images/posts/<slug>/<file>)`.
- **Hugo page bundle** (`content/posts/<slug>/index.md`): saved beside `index.md`, inserted as `![alt](<file>)`.
- **Markdown workspace** (`<dir>/<slug>.md`): saved to `<dir>/assets/<slug>/<file>`, inserted as `![alt](assets/<slug>/<file>)`.

## Keyboard shortcuts

| Shortcut | Action |
| --- | --- |
| `⌘ \` | Toggle posts drawer |
| `⌘ ⇧ P` | Focus Mode (hide preview) |
| `⌘ ⇧ T` | Toggle centre-line scrolling |
| `⌘ ⇧ M` | Toggle raw YAML frontmatter |
| `⌘ ⇧ D` | Switch light / dark theme |
| `⌘ S` | Save immediately |
| `⌘ B` / `⌘ I` / `⌘ K` / `⌘ E` | Bold, italic, link, inline code |

## Project layout

```text
typewriter/
├── cmd/typewriter/     # CLI flags, config wiring, browser launch, graceful shutdown
├── internal/
│   ├── config/         # YAML config loader and workspace resolver
│   ├── hugo/           # Supervised hugo server, rebuild watcher, HTML extractor, proxy
│   ├── markdown/       # Offline goldmark (GFM) renderer and local asset server
│   ├── preview/        # Shared Preview model used by both Hugo and Markdown renderers
│   ├── server/         # net/http JSON API, workspace manager, multipart asset uploads
│   ├── web/            # //go:embed frontend assets (HTML, CSS, vanilla JS, DOM morpher)
│   └── workspace/      # Workspace interface, Hugo & Markdown stores, AST YAML frontmatter
└── notes/              # Go learning notes based on this codebase
```

## Development

```sh
make check      # gofmt check, go vet, golangci-lint, and race-detector tests
make test       # verbose unit and integration tests
make test-race  # tests with Go's race detector and coverage
make fmt        # format all Go files with gofmt
make install    # build and install ~/go/bin/typewriter
```

For extended linting locally, install `golangci-lint` (`brew install golangci-lint`).

If you are learning Go, see [notes/understanding-go.md](notes/understanding-go.md) for a package-by-package walkthrough of the Go patterns used in this repo.

## Roadmap (v3)

Planned improvements to make `typewriter` easier to drop into any setup:

- Zero-config current-directory detection (auto-detect Hugo vs plain Markdown in `.` when no `config.yaml` exists)
- Configurable `content_dir` (default `content/posts`) and `url_prefix` (default `/posts`) per Hugo workspace
- TOML (`+++`) frontmatter support alongside YAML (`---`)
- Cross-platform Windows process lifecycle (`proc_unix.go` / `proc_windows.go`) and browser launch
- Expanded tests: concurrent `Manager.Activate`, `cmd/typewriter` unit tests, `morph.js` DOM patching tests, and CRLF / frontmatter `slug:` edge cases
