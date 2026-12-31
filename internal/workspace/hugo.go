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
	"unicode"
)

// HugoWorkspace implements Workspace over a Hugo site's content directory
// (default content/posts). It supports both flat Markdown files and page
// bundles, keeping slugs immutable after creation.
type HugoWorkspace struct {
	siteDir    string
	contentDir string
	postsDir   string
	urlPrefix  string
	template   string
	now        func() time.Time
}

// NewHugoWorkspace creates a Workspace rooted at a Hugo site's content/posts.
func NewHugoWorkspace(siteDir string) *HugoWorkspace {
	return NewHugoWorkspaceWithOptions(siteDir, "content/posts", "/posts")
}

// NewHugoWorkspaceWithOptions creates a Workspace with custom contentDir
// (e.g. "content/blog") and urlPrefix (e.g. "/blog").
func NewHugoWorkspaceWithOptions(siteDir, contentDir, urlPrefix string) *HugoWorkspace {
	if contentDir == "" {
		contentDir = "content/posts"
	}
	contentDir = filepath.ToSlash(strings.Trim(contentDir, "/"))
	if urlPrefix == "" {
		urlPrefix = "/" + filepath.Base(contentDir)
	}
	urlPrefix = "/" + strings.Trim(urlPrefix, "/")

	return &HugoWorkspace{
		siteDir:    siteDir,
		contentDir: contentDir,
		postsDir:   filepath.Join(siteDir, filepath.FromSlash(contentDir)),
		urlPrefix:  urlPrefix,
		now:        time.Now,
	}
}

// ContentDir returns the configured relative content directory (e.g. "content/posts").
func (w *HugoWorkspace) ContentDir() string {
	return w.contentDir
}

// SetTemplate configures an optional starter body template for newly created posts.
func (w *HugoWorkspace) SetTemplate(tmpl string) {
	w.template = tmpl
}

// SiteDir returns the configured Hugo site root directory.
func (w *HugoWorkspace) SiteDir() string {
	return w.siteDir
}

// List returns summaries for all posts in content/posts, sorted newest first.
func (w *HugoWorkspace) List(_ context.Context) ([]PostSummary, error) {
	entries, err := os.ReadDir(w.postsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []PostSummary{}, nil
		}
		return nil, fmt.Errorf("read posts directory %q: %w", w.postsDir, err)
	}

	summaries := make([]PostSummary, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}

		var (
			slug     string
			filePath string
			isBundle bool
		)

		if entry.IsDir() {
			indexPath := filepath.Join(w.postsDir, name, "index.md")
			info, err := os.Stat(indexPath)
			if err != nil || info.IsDir() {
				continue
			}
			slug = name
			filePath = indexPath
			isBundle = true
		} else {
			if !strings.HasSuffix(name, ".md") || name == "_index.md" {
				continue
			}
			slug = strings.TrimSuffix(name, ".md")
			filePath = filepath.Join(w.postsDir, name)
		}

		post, err := readPostFile(slug, filePath, isBundle)
		if err != nil {
			// Skip unreadable or corrupted files rather than breaking the list.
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

// Get loads a single post by its immutable slug.
func (w *HugoWorkspace) Get(_ context.Context, slug string) (Post, error) {
	filePath, isBundle, err := w.resolvePost(slug)
	if err != nil {
		return Post{}, err
	}
	return readPostFile(slug, filePath, isBundle)
}

// Create creates a new draft flat Markdown post with a unique auto-slugified filename.
func (w *HugoWorkspace) Create(_ context.Context, title string) (Post, error) {
	if err := os.MkdirAll(w.postsDir, 0o755); err != nil {
		return Post{}, fmt.Errorf("create posts directory: %w", err)
	}

	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" {
		cleanTitle = "Untitled"
	}

	baseSlug := Slugify(cleanTitle)
	slug := w.uniqueSlug(baseSlug)

	meta := Metadata{
		Title:       cleanTitle,
		Date:        w.now().Format("2006-01-02"),
		Draft:       true,
		Tags:        []string{},
		Description: "",
	}

	fmYAML, err := UpdateFrontmatter("", meta)
	if err != nil {
		return Post{}, err
	}
	// Include empty tags and description fields in newly created posts so
	// the file matches the site's standard PaperMod frontmatter shape.
	fmYAML, err = ensureDefaultFields(fmYAML)
	if err != nil {
		return Post{}, err
	}

	body := resolveBodyTemplate(w.siteDir, w.template)
	content := FormatDocument(fmYAML, body)
	filePath := filepath.Join(w.postsDir, slug+".md")
	if err := writeFileAtomic(filePath, []byte(content)); err != nil {
		return Post{}, err
	}

	return readPostFile(slug, filePath, false)
}

// Save atomically updates an existing flat post or page bundle on disk.
func (w *HugoWorkspace) Save(_ context.Context, slug string, update PostUpdate) (Post, error) {
	filePath, isBundle, err := w.resolvePost(slug)
	if err != nil {
		return Post{}, err
	}

	rawBytes, err := os.ReadFile(filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Post{}, ErrNotFound
		}
		return Post{}, fmt.Errorf("read post %q: %w", slug, err)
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

	return readPostFile(slug, filePath, isBundle)
}

// Delete removes a flat post file or page bundle directory.
func (w *HugoWorkspace) Delete(_ context.Context, slug string) error {
	filePath, isBundle, err := w.resolvePost(slug)
	if err != nil {
		return err
	}
	if isBundle {
		bundleDir := filepath.Dir(filePath)
		if err := os.RemoveAll(bundleDir); err != nil {
			return fmt.Errorf("delete page bundle %q: %w", slug, err)
		}
		return nil
	}
	if err := os.Remove(filePath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return fmt.Errorf("delete post %q: %w", slug, err)
	}
	return nil
}

// SaveAsset stores an uploaded image in the post's page bundle directory (for
// bundle posts) or under static/images/posts/<slug>/ (for flat Markdown posts).
func (w *HugoWorkspace) SaveAsset(_ context.Context, slug, filename string, data []byte) (SavedAsset, error) {
	filePath, isBundle, err := w.resolvePost(slug)
	if err != nil {
		return SavedAsset{}, err
	}

	post, err := readPostFile(slug, filePath, isBundle)
	if err != nil {
		return SavedAsset{}, err
	}

	var (
		targetDir   string
		markdownURL string
		previewURL  string
	)

	section := filepath.Base(w.contentDir)
	if isBundle {
		targetDir = filepath.Dir(filePath)
	} else {
		targetDir = filepath.Join(w.siteDir, "static", "images", section, slug)
	}

	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return SavedAsset{}, fmt.Errorf("create asset directory: %w", err)
	}

	uniqueName, err := uniqueImageFilename(targetDir, filename)
	if err != nil {
		return SavedAsset{}, err
	}

	if err := writeFileAtomic(filepath.Join(targetDir, uniqueName), data); err != nil {
		return SavedAsset{}, err
	}

	if isBundle {
		markdownURL = uniqueName
		previewURL = "/site" + w.urlPrefix + "/" + post.URLSlug + "/" + uniqueName
	} else {
		markdownURL = "/images/" + section + "/" + slug + "/" + uniqueName
		previewURL = "/site/images/" + section + "/" + slug + "/" + uniqueName
	}

	return SavedAsset{
		Filename:    uniqueName,
		MarkdownURL: markdownURL,
		PreviewURL:  previewURL,
	}, nil
}

// ValidateSlug guards against path traversal and illegal filenames.
func ValidateSlug(slug string) error {
	if slug == "" || slug == "." || slug == ".." || slug == "_index" {
		return ErrInvalidSlug
	}
	if strings.HasPrefix(slug, ".") {
		return ErrInvalidSlug
	}
	if strings.ContainsAny(slug, `/\`) || strings.ContainsRune(slug, 0) {
		return ErrInvalidSlug
	}
	if strings.Contains(slug, "..") {
		return ErrInvalidSlug
	}
	return nil
}

// Slugify turns a post title into a URL-friendly lowercase kebab-case slug.
func Slugify(title string) string {
	var b strings.Builder
	lastDash := false

	for _, r := range strings.ToLower(strings.TrimSpace(title)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastDash = false
		case unicode.IsSpace(r) || r == '-' || r == '_' || r == '/' || r == '.':
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		case r == '\'' || r == '’':
			// Drop apostrophes cleanly (e.g. "don't" -> "dont").
		default:
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}

	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "untitled"
	}
	return slug
}

func (w *HugoWorkspace) uniqueSlug(base string) string {
	candidate := base
	for n := 2; w.slugExists(candidate); n++ {
		candidate = fmt.Sprintf("%s-%d", base, n)
	}
	return candidate
}

func (w *HugoWorkspace) slugExists(slug string) bool {
	if _, err := os.Stat(filepath.Join(w.postsDir, slug+".md")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(w.postsDir, slug)); err == nil {
		return true
	}
	return false
}

func (w *HugoWorkspace) resolvePost(slug string) (path string, isBundle bool, err error) {
	if err := ValidateSlug(slug); err != nil {
		return "", false, err
	}

	flatPath := filepath.Join(w.postsDir, slug+".md")
	if info, err := os.Stat(flatPath); err == nil && !info.IsDir() {
		return flatPath, false, nil
	}

	bundlePath := filepath.Join(w.postsDir, slug, "index.md")
	if info, err := os.Stat(bundlePath); err == nil && !info.IsDir() {
		return bundlePath, true, nil
	}

	return "", false, ErrNotFound
}

func readPostFile(slug, filePath string, isBundle bool) (Post, error) {
	info, err := os.Stat(filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Post{}, ErrNotFound
		}
		return Post{}, fmt.Errorf("stat post %q: %w", slug, err)
	}

	rawBytes, err := os.ReadFile(filePath)
	if err != nil {
		return Post{}, fmt.Errorf("read post %q: %w", slug, err)
	}

	fm, format, body := SplitDocumentWithFormat(string(rawBytes))
	meta, err := ParseMetadataWithFormat(fm, format)
	if err != nil {
		return Post{}, err
	}

	urlSlug := slug
	if meta.URLSlug != "" {
		urlSlug = meta.URLSlug
	}
	title := meta.Title
	if title == "" {
		title = slug
	}
	words := CountWords(body)

	return Post{
		PostSummary: PostSummary{
			Slug:        slug,
			URLSlug:     urlSlug,
			Title:       title,
			Date:        meta.Date,
			Draft:       meta.Draft,
			Tags:        meta.Tags,
			Description: meta.Description,
			WordCount:   words,
			ReadingTime: EstimateReadingTime(words),
			UpdatedAt:   info.ModTime().UTC(),
			IsBundle:    isBundle,
		},
		Body:           body,
		RawFrontmatter: fm,
	}, nil
}

func ensureDefaultFields(fmYAML string) (string, error) {
	mapping, doc, err := parseMappingNode(fmYAML)
	if err != nil {
		return "", err
	}
	if lookupNode(mapping, "tags") == nil {
		setTagsField(mapping, []string{})
	}
	if lookupNode(mapping, "description") == nil {
		setStringField(mapping, "description", "")
	}
	return encodeYAMLNode(doc)
}

// writeFileAtomic writes data to a dotfile in the same directory and renames
// it into place so Hugo never observes a half-written Markdown file.
func writeFileAtomic(targetPath string, data []byte) error {
	dir := filepath.Dir(targetPath)
	tmp, err := os.CreateTemp(dir, ".typewriter-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()

	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}

	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("rename temp file into place: %w", err)
	}
	return nil
}
