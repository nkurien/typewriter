package workspace

import (
	"context"
	"errors"
	"strings"
	"time"
)

// Sentinel errors allow the HTTP layer to map domain errors cleanly via errors.Is.
var (
	ErrNotFound           = errors.New("post not found")
	ErrInvalidSlug        = errors.New("invalid post slug")
	ErrInvalidFrontmatter = errors.New("invalid YAML frontmatter")
	ErrUnsupportedAsset   = errors.New("unsupported image file type")
)

// SavedAsset describes an uploaded image saved into a workspace.
type SavedAsset struct {
	Filename    string `json:"filename"`
	MarkdownURL string `json:"markdownUrl"`
	PreviewURL  string `json:"previewUrl"`
}

// AssetStore is implemented by workspaces that support uploading images.
type AssetStore interface {
	SaveAsset(ctx context.Context, slug, filename string, data []byte) (SavedAsset, error)
}

// PostSummary holds metadata displayed in the posts drawer and header.
type PostSummary struct {
	Slug        string    `json:"slug"`
	URLSlug     string    `json:"urlSlug"`
	Title       string    `json:"title"`
	Date        string    `json:"date"`
	Draft       bool      `json:"draft"`
	Tags        []string  `json:"tags"`
	Description string    `json:"description"`
	WordCount   int       `json:"wordCount"`
	ReadingTime int       `json:"readingTime"`
	UpdatedAt   time.Time `json:"updatedAt"`
	IsBundle    bool      `json:"isBundle"`
}

// Post is a complete editable document returned to the writing room.
type Post struct {
	PostSummary
	Body           string `json:"body"`
	RawFrontmatter string `json:"rawFrontmatter"`
}

// PostUpdate carries edits from the client back to the workspace store.
type PostUpdate struct {
	Title          string   `json:"title"`
	Date           string   `json:"date"`
	Draft          bool     `json:"draft"`
	Tags           []string `json:"tags"`
	Description    string   `json:"description"`
	Body           string   `json:"body"`
	UseRawYAML     bool     `json:"useRawYaml,omitempty"`
	RawFrontmatter string   `json:"rawFrontmatter,omitempty"`
}

// Workspace is the storage abstraction for typewriter.
// v1 implements HugoWorkspace (content/posts/*.md and page bundles).
// v2 can implement a MarkdownWorkspace for a standalone journal folder without
// changing the HTTP server or frontend.
type Workspace interface {
	List(ctx context.Context) ([]PostSummary, error)
	Get(ctx context.Context, slug string) (Post, error)
	Create(ctx context.Context, title string) (Post, error)
	Save(ctx context.Context, slug string, update PostUpdate) (Post, error)
	Delete(ctx context.Context, slug string) error
}

// CountWords counts prose words in a Markdown body.
func CountWords(body string) int {
	return len(strings.Fields(body))
}

// EstimateReadingTime estimates reading duration in minutes at ~200 words/min.
func EstimateReadingTime(words int) int {
	if words <= 0 {
		return 0
	}
	mins := (words + 199) / 200
	if mins < 1 {
		return 1
	}
	return mins
}
