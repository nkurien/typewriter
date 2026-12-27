package markdown

import (
	"bytes"
	"context"
	"fmt"
	stdhtml "html"
	"net/http"
	"path"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/nkurien/typewriter/internal/preview"
	"github.com/nkurien/typewriter/internal/workspace"
)

// AssetPrefix is the URL prefix under which local workspace assets are served.
const AssetPrefix = "/site"

// Renderer renders plain Markdown workspace entries using goldmark so local
// journals work completely offline without Hugo.
type Renderer struct {
	ws      workspace.Workspace
	rootDir string
	md      goldmark.Markdown
}

// NewRenderer creates a goldmark-backed Renderer for a local Markdown folder.
func NewRenderer(ws workspace.Workspace, rootDir string) *Renderer {
	md := goldmark.New(
		goldmark.WithExtensions(
			extension.GFM,
			extension.Typographer,
		),
	)
	return &Renderer{
		ws:      ws,
		rootDir: rootDir,
		md:      md,
	}
}

// BuildGeneration returns 0 because goldmark renders synchronously on demand.
func (r *Renderer) BuildGeneration() uint64 { return 0 }

// Render loads a post from the workspace and renders it into PaperMod-compatible
// <article class="post-single"> markup styled with /journal.css.
func (r *Renderer) Render(ctx context.Context, slug string, _ uint64) (preview.Preview, error) {
	post, err := r.ws.Get(ctx, slug)
	if err != nil {
		return preview.Preview{}, err
	}

	var bodyBuf bytes.Buffer
	if err := r.md.Convert([]byte(post.Body), &bodyBuf); err != nil {
		return preview.Preview{}, fmt.Errorf("render markdown %q: %w", slug, err)
	}

	rewrittenBody := rewriteLocalAssets(bodyBuf.String(), AssetPrefix)

	var article strings.Builder
	article.WriteString(`<article class="post-single">`)
	article.WriteString(`<header class="post-header">`)
	article.WriteString(`<h1 class="post-title">`)
	article.WriteString(stdhtml.EscapeString(post.Title))
	article.WriteString(`</h1>`)

	if strings.TrimSpace(post.Description) != "" {
		article.WriteString(`<div class="post-description">`)
		article.WriteString(stdhtml.EscapeString(post.Description))
		article.WriteString(`</div>`)
	}

	metaParts := make([]string, 0, 2)
	if post.Date != "" {
		metaParts = append(metaParts, stdhtml.EscapeString(post.Date))
	}
	if post.ReadingTime > 0 {
		metaParts = append(metaParts, fmt.Sprintf("%d min read", post.ReadingTime))
	}
	if len(metaParts) > 0 {
		article.WriteString(`<div class="post-meta">`)
		article.WriteString(strings.Join(metaParts, " · "))
		article.WriteString(`</div>`)
	}
	article.WriteString(`</header>`)

	article.WriteString(`<div class="post-content">`)
	article.WriteString(rewrittenBody)
	article.WriteString(`</div>`)

	if len(post.Tags) > 0 {
		article.WriteString(`<footer class="post-footer"><ul class="post-tags">`)
		for _, tag := range post.Tags {
			article.WriteString(`<li><span>`)
			article.WriteString(stdhtml.EscapeString(tag))
			article.WriteString(`</span></li>`)
		}
		article.WriteString(`</ul></footer>`)
	}

	article.WriteString(`</article>`)

	return preview.Preview{
		ArticleHTML: article.String(),
		Stylesheets: []string{"/journal.css"},
		InlineCSS:   []string{},
		Title:       post.Title,
	}, nil
}

// ProxyHandler serves local images/attachments stored in the journal folder
// under /site/* while refusing dotfiles (e.g. .git or .DS_Store).
func (r *Renderer) ProxyHandler() http.Handler {
	fs := http.FileServer(http.Dir(r.rootDir))
	return http.StripPrefix(AssetPrefix, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if hasDotPathSegment(req.URL.Path) {
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		fs.ServeHTTP(w, req)
	}))
}

// Close satisfies io.Closer cleanly (no background process to stop).
func (r *Renderer) Close() error { return nil }

func hasDotPathSegment(urlPath string) bool {
	cleaned := path.Clean("/" + urlPath)
	for _, seg := range strings.Split(cleaned, "/") {
		if strings.HasPrefix(seg, ".") && seg != "" {
			return true
		}
	}
	return false
}

func rewriteLocalAssets(bodyHTML, prefix string) string {
	nodes, err := html.ParseFragment(strings.NewReader(bodyHTML), &html.Node{
		Type:     html.ElementNode,
		DataAtom: atom.Div,
		Data:     "div",
	})
	if err != nil {
		return bodyHTML
	}

	var rewrite func(*html.Node)
	rewrite = func(n *html.Node) {
		if n.Type == html.ElementNode {
			for i := range n.Attr {
				if n.Attr[i].Key == "src" || n.Attr[i].Key == "poster" {
					n.Attr[i].Val = rewriteLocalURL(n.Attr[i].Val, prefix)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			rewrite(c)
		}
	}

	var out bytes.Buffer
	for _, n := range nodes {
		rewrite(n)
		_ = html.Render(&out, n)
	}
	return out.String()
}

func rewriteLocalURL(raw, prefix string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" ||
		strings.HasPrefix(trimmed, "http://") ||
		strings.HasPrefix(trimmed, "https://") ||
		strings.HasPrefix(trimmed, "//") ||
		strings.HasPrefix(trimmed, "data:") ||
		strings.HasPrefix(trimmed, prefix+"/") {
		return trimmed
	}
	clean := path.Clean("/" + strings.TrimPrefix(trimmed, "./"))
	return prefix + clean
}
