# typewriter

A local, offline-first Markdown editor written in Go. Point it at a Hugo blog for a live preview while you type, or point it at any folder of Markdown files to use as a journal.

## What it does

- Compiles into a single Go binary with the frontend embedded (`//go:embed`). No Node runtime, build step, or internet connection needed.
- Runs `hugo server -D --renderToMemory` in the background, extracts the rendered post and stylesheets, and patches the preview DOM in place so it does not flicker or lose your scroll position.
- Edits YAML (`---`) and TOML (`+++`) frontmatter (`title`, `description`, `date`, `tags`, `draft`) via simple fields at the top of the page while keeping unknown keys and comments intact.
- Supports both flat Hugo posts (`content/posts/slug.md`) and page bundles (`content/posts/slug/index.md`), plus custom `content_dir` and `url_prefix` paths.
- Includes a `mode: markdown` workspace for dated Markdown notes (`YYYY-MM-DD-slug.md`) rendered offline with `goldmark`.
- Lets you switch between multiple configured workspaces from the sidebar without restarting.
- Accepts images via drag-and-drop, clipboard paste (`⌘V`), or the file picker.
- Keeps the writing pane simple: collapsible sidebar (`⌘\`), Focus Mode (`⌘⇧P`), centre-line scrolling (`⌘⇧T`), and synced light/dark mode (`⌘⇧D`).

## Requirements

- Go 1.22+
- [Hugo](https://gohugo.io/) on `PATH` (only needed for `mode: hugo` workspaces)

## Install

```sh
go install github.com/nkurien/typewriter/cmd/typewriter@latest
```

Or from a local clone:

```sh
make install
```

Make sure Go's bin directory is on your `PATH` (for example in `~/.zshrc` on macOS or `~/.bashrc` on Ubuntu):

```sh
export PATH="$HOME/go/bin:$PATH"
```

To update an installed binary to the latest version later:

```sh
typewriter update
```

To check the installed version:

```sh
typewriter version
```

## Usage

With no config file, `typewriter` opens the current directory and auto-detects whether it is a Hugo site or a plain Markdown folder:

```sh
cd my-hugo-blog
typewriter
```

Or pass a directory directly:

```sh
typewriter --mode markdown --site ~/Documents/journal
```

It listens on `http://127.0.0.1:3030`, opens your browser, and stops cleanly (along with any child `hugo` process) on `Ctrl+C`.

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

Create `~/.config/typewriter/config.yaml` to save named workspaces so you can run `typewriter` from any directory:

```yaml
default_workspace: blog
port: 3030
workspaces:
  - name: blog
    mode: hugo
    path: ~/desktop/personal-website
    # Optional overrides (auto-detected if omitted):
    # content_dir: content/posts
    # url_prefix: /posts
  - name: journal
    mode: markdown
    path: ~/Documents/journal
  - name: worklog
    mode: markdown
    path: ~/work-log
    template: |
      yesterday - 
      today - 
```

When more than one workspace is configured, a switcher appears at the top of the posts drawer (`⌘\`). Hugo workspaces start lazily the first time you open them and stay warm if you switch back and forth.

### Entry templates (e.g. daily standup work log)

You can pre-fill new entries in any workspace in two ways:

1. **Inline in `config.yaml`**: add a `template:` field under the workspace (as in the `worklog` example above).
2. **Per-repo dotfile (zero config)**: place a `.typewriter-template.md` file in the root of your workspace folder (for example inside a standalone `work-log` git repo):

```markdown
yesterday - 
today - 
```

Dotfiles are hidden from the entry list automatically, so cloning your work-log repo on another machine (like an Ubuntu laptop) and running `cd ~/work-log && typewriter` picks up the template with no config file required. When you create a new entry with a blank title, `typewriter` creates `YYYY-MM-DD.md` seeded with the template and places your cursor at the end of the first line.

### Uploaded images

Supported formats: `.png`, `.jpg`, `.jpeg`, `.gif`, `.webp`, `.svg`, `.avif` (max 15 MB).

- **Hugo flat post** (`<content_dir>/<slug>.md`): saved to `static/images/<section>/<slug>/<file>`, inserted as `![alt](/images/<section>/<slug>/<file>)`.
- **Hugo page bundle** (`<content_dir>/<slug>/index.md`): saved beside `index.md`, inserted as `![alt](<file>)`.
- **Markdown workspace** (`<dir>/<slug>.md`): saved to `<dir>/assets/<slug>/<file>`, inserted as `![alt](assets/<slug>/<file>)`.

## Keyboard shortcuts

Use `⌘` on macOS or `Ctrl` on Linux/Windows.

| Shortcut | Action |
| --- | --- |
| `⌘ \` | Toggle posts drawer |
| `⌘ ⇧ P` | Focus Mode (hide preview) |
| `⌘ ⇧ T` | Toggle centre-line scrolling |
| `⌘ ⇧ M` | Toggle raw frontmatter |
| `⌘ ⇧ D` | Switch light / dark theme |
| `⌘ S` | Save immediately |
| `⌘ B` / `⌘ I` / `⌘ K` / `⌘ E` | Bold, italic, link, inline code |

## Project layout

```text
typewriter/
├── cmd/typewriter/     # CLI flags, config wiring, browser launch, graceful shutdown
├── internal/
│   ├── config/         # YAML config loader, auto-detection, and workspace resolver
│   ├── hugo/           # Supervised hugo server, rebuild watcher, HTML extractor, proxy
│   ├── markdown/       # Offline goldmark (GFM) renderer and local asset server
│   ├── preview/        # Shared Preview model used by both Hugo and Markdown renderers
│   ├── server/         # net/http JSON API, workspace manager, multipart asset uploads
│   ├── web/            # //go:embed frontend assets (HTML, CSS, vanilla JS, DOM morpher)
│   └── workspace/      # Workspace interface, Hugo & Markdown stores, YAML/TOML frontmatter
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

If you are learning Go, see [notes/understanding-go.md](notes/understanding-go.md) for a walkthrough of the Go patterns used in this repo.
