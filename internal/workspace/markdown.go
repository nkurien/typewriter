package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// MarkdownWorkspace implements Workspace over a standalone folder of Markdown
// files (for local dated notes or journals outside a Hugo site).
type MarkdownWorkspace struct {
	rootDir  string
	template string
	now      func() time.Time
}

// NewMarkdownWorkspace creates a Workspace storing dated .md files in rootDir.
func NewMarkdownWorkspace(rootDir string) *MarkdownWorkspace {
	return NewMarkdownWorkspaceWithTemplate(rootDir, "")
}

// NewMarkdownWorkspaceWithTemplate creates a MarkdownWorkspace that seeds new
// entries with template (falling back to .typewriter-template.md in rootDir).
func NewMarkdownWorkspaceWithTemplate(rootDir, template string) *MarkdownWorkspace {
	return &MarkdownWorkspace{
		rootDir:  rootDir,
		template: template,
		now:      time.Now,
	}
}

// RootDir returns the directory backing this Markdown workspace.
func (w *MarkdownWorkspace) RootDir() string {
	return w.rootDir
}

// List returns summaries for all .md files in rootDir, sorted newest first.
func (w *MarkdownWorkspace) List(_ context.Context) ([]PostSummary, error) {
	entries, err := os.ReadDir(w.rootDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []PostSummary{}, nil
		}
		return nil, fmt.Errorf("read markdown directory %q: %w", w.rootDir, err)
	}

	summaries := make([]PostSummary, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".md") {
			continue
		}
		slug := strings.TrimSuffix(name, ".md")
		post, err := readMarkdownFile(slug, filepath.Join(w.rootDir, name))
		if err != nil {
			continue
		}
		summaries = append(summaries, post.PostSummary)
	}

	sort.Slice(summaries, func(i, j int) bool {
		if summaries[i].Date != summaries[j].Date {
			return summaries[i].Date > summaries[j].Date
		}
		if !summaries[i].UpdatedAt.Equal(summaries[j].UpdatedAt) {
			return summaries[i].UpdatedAt.After(summaries[j].UpdatedAt)
		}
		return summaries[i].Slug < summaries[j].Slug
	})

	return summaries, nil
}

// Get loads a single Markdown entry by slug.
func (w *MarkdownWorkspace) Get(_ context.Context, slug string) (Post, error) {
	filePath, err := w.resolveEntry(slug)
	if err != nil {
		return Post{}, err
	}
	return readMarkdownFile(slug, filePath)
}

// Create creates a new dated Markdown file (YYYY-MM-DD-slug.md or YYYY-MM-DD.md).
func (w *MarkdownWorkspace) Create(_ context.Context, title string) (Post, error) {
	if err := os.MkdirAll(w.rootDir, 0o755); err != nil {
		return Post{}, fmt.Errorf("create markdown directory: %w", err)
	}

	today := w.now().Format("2006-01-02")
	cleanTitle := strings.TrimSpace(title)

	var baseSlug string
	if cleanTitle == "" || strings.EqualFold(cleanTitle, "untitled") {
		cleanTitle = today
		baseSlug = today
	} else {
		baseSlug = today + "-" + Slugify(cleanTitle)
	}

	slug := w.uniqueSlug(baseSlug)

	meta := Metadata{
		Title:       cleanTitle,
		Date:        today,
		Draft:       false,
		Tags:        []string{},
		Description: "",
	}

	fmYAML, err := UpdateFrontmatter("", meta)
	if err != nil {
		return Post{}, err
	}
	fmYAML, err = ensureDefaultFields(fmYAML)
	if err != nil {
		return Post{}, err
	}

	body := resolveBodyTemplate(w.rootDir, w.template)
	content := FormatDocument(fmYAML, body)
	filePath := filepath.Join(w.rootDir, slug+".md")
	if err := writeFileAtomic(filePath, []byte(content)); err != nil {
		return Post{}, err
	}

	return readMarkdownFile(slug, filePath)
}

// Save atomically writes frontmatter and body updates to an existing entry.
func (w *MarkdownWorkspace) Save(_ context.Context, slug string, update PostUpdate) (Post, error) {
	filePath, err := w.resolveEntry(slug)
	if err != nil {
		return Post{}, err
	}

	rawBytes, err := os.ReadFile(filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Post{}, ErrNotFound
		}
		return Post{}, fmt.Errorf("read entry %q: %w", slug, err)
	}

	existingFM, format, _ := SplitDocumentWithFormat(string(rawBytes))
	if format == FormatNone {
		format = FormatYAML
	}

	var nextFM string
	if update.UseRawYAML {
		if err := ValidateRawFrontmatterWithFormat(update.RawFrontmatter, format); err != nil {
			return Post{}, err
		}
		nextFM = update.RawFrontmatter
	} else {
		meta := Metadata{
			Title:       update.Title,
			Date:        update.Date,
			Draft:       update.Draft,
			Tags:        update.Tags,
			Description: update.Description,
		}
		nextFM, err = UpdateFrontmatterWithFormat(existingFM, format, meta)
		if err != nil {
			return Post{}, err
		}
	}

	content := FormatDocumentWithStyle(format, nextFM, update.Body)
	if err := writeFileAtomic(filePath, []byte(content)); err != nil {
		return Post{}, err
	}

	return readMarkdownFile(slug, filePath)
}

// Delete removes a Markdown entry from rootDir.
func (w *MarkdownWorkspace) Delete(_ context.Context, slug string) error {
	filePath, err := w.resolveEntry(slug)
	if err != nil {
		return err
	}
	if err := os.Remove(filePath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return fmt.Errorf("delete entry %q: %w", slug, err)
	}
	return nil
}

// SaveAsset stores an uploaded image under <rootDir>/assets/<slug>/<filename>.
func (w *MarkdownWorkspace) SaveAsset(_ context.Context, slug, filename string, data []byte) (SavedAsset, error) {
	if _, err := w.resolveEntry(slug); err != nil {
		return SavedAsset{}, err
	}

	targetDir := filepath.Join(w.rootDir, "assets", slug)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return SavedAsset{}, fmt.Errorf("create journal asset directory: %w", err)
	}

	uniqueName, err := uniqueImageFilename(targetDir, filename)
	if err != nil {
		return SavedAsset{}, err
	}

	if err := writeFileAtomic(filepath.Join(targetDir, uniqueName), data); err != nil {
		return SavedAsset{}, err
	}

	rel := "assets/" + slug + "/" + uniqueName
	return SavedAsset{
		Filename:    uniqueName,
		MarkdownURL: rel,
		PreviewURL:  "/site/" + rel,
	}, nil
}

func (w *MarkdownWorkspace) uniqueSlug(base string) string {
	candidate := base
	for n := 2; ; n++ {
		if _, err := os.Stat(filepath.Join(w.rootDir, candidate+".md")); os.IsNotExist(err) {
			return candidate
		}
		candidate = fmt.Sprintf("%s-%d", base, n)
	}
}

func (w *MarkdownWorkspace) resolveEntry(slug string) (string, error) {
	if err := ValidateSlug(slug); err != nil {
		return "", err
	}
	filePath := filepath.Join(w.rootDir, slug+".md")
	info, err := os.Stat(filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", ErrNotFound
		}
		return "", err
	}
	if info.IsDir() {
		return "", ErrNotFound
	}
	return filePath, nil
}

func readMarkdownFile(slug, filePath string) (Post, error) {
	post, err := readPostFile(slug, filePath, false)
	if err != nil {
		return Post{}, err
	}

	// If an existing Markdown file has no date in frontmatter, infer YYYY-MM-DD
	// from a dated filename prefix (e.g. 2026-12-27-sunday-notes.md).
	if post.Date == "" && len(slug) >= 10 && isYYYYMMDD(slug[:10]) {
		post.Date = slug[:10]
	}

	// If no frontmatter title was set, check for a leading `# Heading`.
	if post.Title == slug {
		if heading := extractLeadingH1(post.Body); heading != "" {
			post.Title = heading
		}
	}

	return post, nil
}

func extractLeadingH1(body string) string {
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
		}
		break
	}
	return ""
}
