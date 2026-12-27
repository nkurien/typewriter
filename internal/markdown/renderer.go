package markdown

import (
	"bytes"
	"context"
	"fmt"
	stdhtml "html"
	"net/http"
	"path"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	gmhtml "github.com/yuin/goldmark/renderer/html"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/nkurien/typewriter/internal/preview"
	"github.com/nkurien/typewriter/internal/workspace"
)

// AssetPrefix is the URL prefix under which local workspace assets are served.
const AssetPrefix = "/site"

var sharedGoldmark = goldmark.New(
	goldmark.WithExtensions(
		extension.GFM,
		extension.Typographer,
	),
	goldmark.WithRendererOptions(
		gmhtml.WithUnsafe(),
	),
)

// RenderBodyHTML renders raw Markdown prose to HTML using goldmark (GFM + smart
// typography), expands PaperMod {{< figure ... >}} shortcodes, strips <script>
// tags, and rewrites relative asset URLs under assetPrefix relative to pagePath.
func RenderBodyHTML(body, pagePath, assetPrefix string) (string, error) {
	expanded := expandFigureShortcodes(body)
	var bodyBuf bytes.Buffer
	if err := sharedGoldmark.Convert([]byte(expanded), &bodyBuf); err != nil {
		return "", fmt.Errorf("render markdown body: %w", err)
	}
	return rewriteLocalAssets(bodyBuf.String(), pagePath, assetPrefix), nil
}

// Renderer renders plain Markdown workspace entries using goldmark so local
// journals work completely offline without Hugo.
type Renderer struct {
	ws      workspace.Workspace
	rootDir string
	md      goldmark.Markdown
}

// NewRenderer creates a goldmark-backed Renderer for a local Markdown folder.
func NewRenderer(ws workspace.Workspace, rootDir string) *Renderer {
	return &Renderer{
		ws:      ws,
		rootDir: rootDir,
		md:      sharedGoldmark,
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

	rewrittenBody, err := RenderBodyHTML(post.Body, "/", AssetPrefix)
	if err != nil {
		return preview.Preview{}, fmt.Errorf("render markdown %q: %w", slug, err)
	}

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

func rewriteLocalAssets(bodyHTML, pagePath, prefix string) string {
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
		var next *html.Node
		for c := n.FirstChild; c != nil; c = next {
			next = c.NextSibling
			if c.Type == html.ElementNode && c.Data == "script" {
				n.RemoveChild(c)
				continue
			}
			if c.Type == html.ElementNode {
				cleanAttrs := c.Attr[:0]
				for _, attr := range c.Attr {
					// Strip inline event handlers for local preview safety.
					if strings.HasPrefix(strings.ToLower(attr.Key), "on") {
						continue
					}
					if attr.Key == "src" || attr.Key == "poster" {
						attr.Val = rewriteLocalURL(attr.Val, pagePath, prefix)
					}
					cleanAttrs = append(cleanAttrs, attr)
				}
				c.Attr = cleanAttrs
			}
			rewrite(c)
		}
	}

	var out bytes.Buffer
	for _, n := range nodes {
		if n.Type == html.ElementNode && n.Data == "script" {
			continue
		}
		if n.Type == html.ElementNode {
			cleanAttrs := n.Attr[:0]
			for _, attr := range n.Attr {
				if strings.HasPrefix(strings.ToLower(attr.Key), "on") {
					continue
				}
				if attr.Key == "src" || attr.Key == "poster" {
					attr.Val = rewriteLocalURL(attr.Val, pagePath, prefix)
				}
				cleanAttrs = append(cleanAttrs, attr)
			}
			n.Attr = cleanAttrs
		}
		rewrite(n)
		_ = html.Render(&out, n)
	}
	return out.String()
}

func rewriteLocalURL(raw, pagePath, prefix string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" ||
		strings.HasPrefix(trimmed, "http://") ||
		strings.HasPrefix(trimmed, "https://") ||
		strings.HasPrefix(trimmed, "//") ||
		strings.HasPrefix(trimmed, "data:") ||
		strings.HasPrefix(trimmed, prefix+"/") {
		return trimmed
	}

	// Preserve URL fragment (e.g. PaperMod's #center suffix) while cleaning path.
	frag := ""
	if idx := strings.IndexByte(trimmed, '#'); idx >= 0 {
		frag = trimmed[idx:]
		trimmed = trimmed[:idx]
	}

	if strings.HasPrefix(trimmed, "/") {
		return prefix + path.Clean(trimmed) + frag
	}
	base := pagePath
	if base == "" {
		base = "/"
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	clean := path.Clean(path.Join(base, strings.TrimPrefix(trimmed, "./")))
	if !strings.HasPrefix(clean, "/") {
		clean = "/" + clean
	}
	return prefix + clean + frag
}

var (
	figureShortcodeRE = regexp.MustCompile(`\{\{<\s*figure\s+([^>]+?)\s*>\}\}`)
	shortcodeAttrRE   = regexp.MustCompile(`([a-zA-Z0-9_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"']+))`)
)

// expandFigureShortcodes converts PaperMod {{< figure ... >}} shortcodes outside
// fenced code blocks into matching <figure><img></figure> HTML so live in-memory
// previews match Hugo's rendered output without flicker.
func expandFigureShortcodes(body string) string {
	if !strings.Contains(body, "{{<") {
		return body
	}

	lines := strings.Split(body, "\n")
	inFence := false
	fenceChar := byte(0)

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			ch := trimmed[0]
			if !inFence {
				inFence = true
				fenceChar = ch
			} else if ch == fenceChar {
				inFence = false
			}
			continue
		}
		if inFence || !strings.Contains(line, "{{<") {
			continue
		}

		lines[i] = figureShortcodeRE.ReplaceAllStringFunc(line, renderFigureShortcodeHTML)
	}

	return strings.Join(lines, "\n")
}

func renderFigureShortcodeHTML(match string) string {
	sub := figureShortcodeRE.FindStringSubmatch(match)
	if len(sub) < 2 {
		return match
	}

	attrs := make(map[string]string)
	for _, m := range shortcodeAttrRE.FindAllStringSubmatch(sub[1], -1) {
		key := strings.ToLower(m[1])
		val := m[2]
		if val == "" {
			val = m[3]
		}
		if val == "" {
			val = m[4]
		}
		attrs[key] = val
	}

	src := attrs["src"]
	if src == "" {
		return match
	}

	var b strings.Builder
	b.WriteString("<figure")
	var classes []string
	if attrs["align"] == "center" {
		classes = append(classes, "align-center")
	}
	if attrs["class"] != "" {
		classes = append(classes, attrs["class"])
	}
	if len(classes) > 0 {
		b.WriteString(` class="`)
		b.WriteString(stdhtml.EscapeString(strings.Join(classes, " ")))
		b.WriteByte('"')
	}
	b.WriteString("><img loading=\"lazy\" src=\"")
	imgSrc := src
	if attrs["align"] == "center" && !strings.Contains(imgSrc, "#") {
		imgSrc += "#center"
	}
	b.WriteString(stdhtml.EscapeString(imgSrc))
	b.WriteByte('"')

	alt := attrs["alt"]
	if alt == "" {
		alt = attrs["caption"]
	}
	if alt != "" {
		b.WriteString(` alt="`)
		b.WriteString(stdhtml.EscapeString(alt))
		b.WriteByte('"')
	}
	if w := attrs["width"]; w != "" {
		b.WriteString(` width="`)
		b.WriteString(stdhtml.EscapeString(w))
		b.WriteByte('"')
	}
	if h := attrs["height"]; h != "" {
		b.WriteString(` height="`)
		b.WriteString(stdhtml.EscapeString(h))
		b.WriteByte('"')
	}
	b.WriteString(" />")

	if attrs["title"] != "" || attrs["caption"] != "" {
		b.WriteString("<figcaption>")
		if attrs["title"] != "" {
			b.WriteString(stdhtml.EscapeString(attrs["title"]))
		}
		if attrs["caption"] != "" {
			b.WriteString("<p>")
			b.WriteString(stdhtml.EscapeString(attrs["caption"]))
			b.WriteString("</p>")
		}
		b.WriteString("</figcaption>")
	}

	b.WriteString("</figure>")
	return b.String()
}
