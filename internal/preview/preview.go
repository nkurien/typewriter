package preview

import "errors"

// ErrNotFound is returned when a rendered preview cannot be found for a post.
var ErrNotFound = errors.New("preview page not found")

// Preview contains the extracted or rendered article HTML and stylesheets
// needed to patch typewriter's isolated preview frame in place.
type Preview struct {
	ArticleHTML string   `json:"articleHtml"`
	Stylesheets []string `json:"stylesheets"`
	InlineCSS   []string `json:"inlineCss"`
	Title       string   `json:"title"`
}
