package hugo

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"

	"golang.org/x/net/html"
)

// ErrArticleNotFound is returned when Hugo's rendered page does not contain
// a PaperMod <article class="post-single"> (or fallback <main>) element.
var ErrArticleNotFound = errors.New("article element not found in rendered HTML")

// Preview contains the extracted post article HTML and stylesheets needed to
// render a PaperMod post inside typewriter's isolated preview frame.
type Preview struct {
	ArticleHTML string   `json:"articleHtml"`
	Stylesheets []string `json:"stylesheets"`
	InlineCSS   []string `json:"inlineCss"`
	Title       string   `json:"title"`
}

// ExtractPreview parses a full Hugo HTML document, extracts <article class="post-single">
// (falling back to <main>), collects stylesheet links and inline <style> blocks,
// strips <script> elements from the article, and rewrites local asset URLs under
// proxyPrefix (e.g. "/hugo").
func ExtractPreview(r io.Reader, pagePath, hugoBaseURL, proxyPrefix string) (Preview, error) {
	doc, err := html.Parse(r)
	if err != nil {
		return Preview{}, fmt.Errorf("parse Hugo HTML: %w", err)
	}

	proxyPrefix = strings.TrimRight(proxyPrefix, "/")
	if !strings.HasSuffix(pagePath, "/") {
		pagePath += "/"
	}

	var (
		preview       Preview
		articleNode   *html.Node
		fallbackMain  *html.Node
		seenStyleHref = make(map[string]struct{})
	)
	preview.Stylesheets = []string{}
	preview.InlineCSS = []string{}

	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "title":
				if preview.Title == "" && n.FirstChild != nil && n.FirstChild.Type == html.TextNode {
					preview.Title = strings.TrimSpace(n.FirstChild.Data)
				}
			case "link":
				if isStylesheetLink(n) {
					if href := getAttr(n, "href"); href != "" {
						rewritten := rewriteURL(href, pagePath, hugoBaseURL, proxyPrefix, false)
						if _, dup := seenStyleHref[rewritten]; !dup {
							seenStyleHref[rewritten] = struct{}{}
							preview.Stylesheets = append(preview.Stylesheets, rewritten)
						}
					}
				}
			case "style":
				if css := collectText(n); strings.TrimSpace(css) != "" {
					preview.InlineCSS = append(preview.InlineCSS, css)
				}
			case "article":
				if articleNode == nil && hasClass(n, "post-single") {
					articleNode = n
				}
			case "main":
				if fallbackMain == nil {
					fallbackMain = n
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)

	target := articleNode
	if target == nil {
		target = fallbackMain
	}
	if target == nil {
		return Preview{}, ErrArticleNotFound
	}

	sanitizeAndRewrite(target, pagePath, hugoBaseURL, proxyPrefix)

	var buf bytes.Buffer
	if err := html.Render(&buf, target); err != nil {
		return Preview{}, fmt.Errorf("render extracted article: %w", err)
	}
	preview.ArticleHTML = buf.String()

	return preview, nil
}

func sanitizeAndRewrite(root *html.Node, pagePath, hugoBaseURL, proxyPrefix string) {
	var next *html.Node
	for c := root.FirstChild; c != nil; c = next {
		next = c.NextSibling
		if c.Type == html.ElementNode && c.Data == "script" {
			root.RemoveChild(c)
			continue
		}
		if c.Type == html.ElementNode {
			rewriteElementAttrs(c, pagePath, hugoBaseURL, proxyPrefix)
		}
		sanitizeAndRewrite(c, pagePath, hugoBaseURL, proxyPrefix)
	}
}

func rewriteElementAttrs(n *html.Node, pagePath, hugoBaseURL, proxyPrefix string) {
	for i := range n.Attr {
		key := n.Attr[i].Key
		val := n.Attr[i].Val
		switch {
		case key == "src" || key == "poster":
			n.Attr[i].Val = rewriteURL(val, pagePath, hugoBaseURL, proxyPrefix, false)
		case key == "srcset":
			n.Attr[i].Val = rewriteSrcset(val, pagePath, hugoBaseURL, proxyPrefix)
		case key == "href" && n.Data == "a":
			n.Attr[i].Val = rewriteURL(val, pagePath, hugoBaseURL, proxyPrefix, true)
		}
	}
}

func rewriteSrcset(srcset, pagePath, hugoBaseURL, proxyPrefix string) string {
	parts := strings.Split(srcset, ",")
	for i, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		fields := strings.Fields(trimmed)
		fields[0] = rewriteURL(fields[0], pagePath, hugoBaseURL, proxyPrefix, false)
		parts[i] = strings.Join(fields, " ")
	}
	return strings.Join(parts, ", ")
}

func rewriteURL(raw, pagePath, hugoBaseURL, proxyPrefix string, isAnchor bool) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return raw
	}
	// Never rewrite in-page anchors, data URIs, mailto, or tel links.
	if strings.HasPrefix(trimmed, "#") ||
		strings.HasPrefix(trimmed, "data:") ||
		strings.HasPrefix(trimmed, "mailto:") ||
		strings.HasPrefix(trimmed, "tel:") ||
		strings.HasPrefix(trimmed, "javascript:") {
		return trimmed
	}

	// Handle absolute URLs pointing back to our local Hugo server.
	if hugoBaseURL != "" {
		baseTrimmed := strings.TrimRight(hugoBaseURL, "/")
		if strings.HasPrefix(trimmed, baseTrimmed+"/") {
			rel := strings.TrimPrefix(trimmed, baseTrimmed)
			return proxyPrefix + rel
		}
		if trimmed == baseTrimmed {
			return proxyPrefix + "/"
		}
	}

	// Leave external http(s) and protocol-relative URLs untouched.
	if strings.HasPrefix(trimmed, "http://") ||
		strings.HasPrefix(trimmed, "https://") ||
		strings.HasPrefix(trimmed, "//") {
		return trimmed
	}

	// Root-relative path (e.g. /assets/css/stylesheet.css or /images/hero.png).
	if strings.HasPrefix(trimmed, "/") {
		if strings.HasPrefix(trimmed, proxyPrefix+"/") {
			return trimmed
		}
		return proxyPrefix + trimmed
	}

	// Relative path inside a page bundle (e.g. photo.jpg -> /hugo/posts/slug/photo.jpg).
	// Preserve query string / fragment if present.
	u, err := url.Parse(trimmed)
	if err != nil {
		return trimmed
	}
	if isAnchor && u.Path == "" {
		return trimmed
	}
	resolvedPath := path.Clean(path.Join(pagePath, u.Path))
	if !strings.HasPrefix(resolvedPath, "/") {
		resolvedPath = "/" + resolvedPath
	}
	if strings.HasSuffix(u.Path, "/") && !strings.HasSuffix(resolvedPath, "/") {
		resolvedPath += "/"
	}
	u.Path = proxyPrefix + resolvedPath
	return u.String()
}

func isStylesheetLink(n *html.Node) bool {
	rel := strings.ToLower(getAttr(n, "rel"))
	for _, token := range strings.Fields(rel) {
		if token == "stylesheet" {
			return true
		}
	}
	return false
}

func hasClass(n *html.Node, want string) bool {
	classAttr := getAttr(n, "class")
	for _, token := range strings.Fields(classAttr) {
		if token == want {
			return true
		}
	}
	return false
}

func getAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func collectText(n *html.Node) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
	}
	return b.String()
}
