package workspace

import (
	"bytes"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// Metadata represents the standard PaperMod frontmatter fields managed by the UI.
type Metadata struct {
	Title       string
	Date        string
	Draft       bool
	Tags        []string
	Description string
	URLSlug     string // Read-only from frontmatter `slug` if present
}

// FrontmatterFormat identifies the frontmatter syntax used by a Markdown file.
type FrontmatterFormat string

const (
	FormatNone FrontmatterFormat = ""
	FormatYAML FrontmatterFormat = "yaml"
	FormatTOML FrontmatterFormat = "toml"
)

// SplitDocument separates YAML or TOML frontmatter from the Markdown body.
func SplitDocument(raw string) (frontmatter string, hasFrontmatter bool, body string) {
	fm, format, b := SplitDocumentWithFormat(raw)
	return fm, format != FormatNone, b
}

// SplitDocumentWithFormat separates YAML (---) or TOML (+++) frontmatter from
// the Markdown body and reports which format was detected.
func SplitDocumentWithFormat(raw string) (frontmatter string, format FrontmatterFormat, body string) {
	normalised := strings.ReplaceAll(raw, "\r\n", "\n")

	var delim string
	switch {
	case strings.HasPrefix(normalised, "---\n") || normalised == "---":
		delim = "---"
		format = FormatYAML
	case strings.HasPrefix(normalised, "+++\n") || normalised == "+++":
		delim = "+++"
		format = FormatTOML
	default:
		return "", FormatNone, normalised
	}

	rest := strings.TrimPrefix(normalised, delim+"\n")
	lines := strings.Split(rest, "\n")

	for i, line := range lines {
		if strings.TrimRight(line, " \t") == delim {
			fm := strings.Join(lines[:i], "\n")
			if fm != "" {
				fm += "\n"
			}
			bodyLines := lines[i+1:]
			// Strip a single blank separator line right after the closing delimiter
			// so the editor starts on the first line of prose.
			if len(bodyLines) > 0 && bodyLines[0] == "" {
				bodyLines = bodyLines[1:]
			}
			return fm, format, strings.Join(bodyLines, "\n")
		}
	}

	// Opening delimiter without a closing delimiter: treat as plain body.
	return "", FormatNone, normalised
}

// FormatDocument combines YAML frontmatter and Markdown body back into a file.
func FormatDocument(frontmatterYAML, body string) string {
	return FormatDocumentWithStyle(FormatYAML, frontmatterYAML, body)
}

// FormatDocumentWithStyle combines frontmatter and body using the matching
// delimiter (+++ for TOML, --- for YAML).
func FormatDocumentWithStyle(format FrontmatterFormat, frontmatterText, body string) string {
	delim := "---"
	if format == FormatTOML {
		delim = "+++"
	}
	var b strings.Builder
	b.WriteString(delim)
	b.WriteByte('\n')
	fm := strings.ReplaceAll(frontmatterText, "\r\n", "\n")
	fm = strings.TrimLeft(fm, "\n")
	if fm != "" {
		b.WriteString(fm)
		if !strings.HasSuffix(fm, "\n") {
			b.WriteByte('\n')
		}
	}
	b.WriteString(delim)
	b.WriteByte('\n')

	cleanBody := strings.ReplaceAll(body, "\r\n", "\n")
	if cleanBody != "" {
		b.WriteByte('\n')
		b.WriteString(cleanBody)
		if !strings.HasSuffix(cleanBody, "\n") {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// ParseMetadataWithFormat parses YAML or TOML frontmatter into Metadata.
func ParseMetadataWithFormat(frontmatterText string, format FrontmatterFormat) (Metadata, error) {
	if format == FormatTOML {
		return ParseTOMLMetadata(frontmatterText)
	}
	return ParseMetadata(frontmatterText)
}

// UpdateFrontmatterWithFormat updates standard fields in YAML or TOML frontmatter.
func UpdateFrontmatterWithFormat(existingFM string, format FrontmatterFormat, meta Metadata) (string, error) {
	if format == FormatTOML {
		return UpdateTOMLFrontmatter(existingFM, meta)
	}
	return UpdateFrontmatter(existingFM, meta)
}

// ValidateRawFrontmatterWithFormat validates user-edited raw YAML or TOML frontmatter.
func ValidateRawFrontmatterWithFormat(rawFM string, format FrontmatterFormat) error {
	if format == FormatTOML {
		return ValidateRawTOMLFrontmatter(rawFM)
	}
	return ValidateRawFrontmatter(rawFM)
}

// ParseMetadata extracts the standard PaperMod fields from YAML frontmatter.
func ParseMetadata(frontmatterYAML string) (Metadata, error) {
	meta := Metadata{
		Tags: []string{},
	}
	if strings.TrimSpace(frontmatterYAML) == "" {
		return meta, nil
	}

	mapping, _, err := parseMappingNode(frontmatterYAML)
	if err != nil {
		return Metadata{}, err
	}

	if v := lookupNode(mapping, "title"); v != nil && v.Kind == yaml.ScalarNode {
		meta.Title = v.Value
	}
	if v := lookupNode(mapping, "date"); v != nil && v.Kind == yaml.ScalarNode {
		meta.Date = normalizeDate(v.Value)
	}
	if v := lookupNode(mapping, "draft"); v != nil && v.Kind == yaml.ScalarNode {
		meta.Draft = strings.EqualFold(strings.TrimSpace(v.Value), "true")
	}
	if v := lookupNode(mapping, "description"); v != nil && v.Kind == yaml.ScalarNode {
		meta.Description = v.Value
	}
	if v := lookupNode(mapping, "slug"); v != nil && v.Kind == yaml.ScalarNode {
		meta.URLSlug = strings.TrimSpace(v.Value)
	}
	if v := lookupNode(mapping, "tags"); v != nil {
		switch v.Kind {
		case yaml.SequenceNode:
			tags := make([]string, 0, len(v.Content))
			for _, item := range v.Content {
				if item.Kind == yaml.ScalarNode {
					tag := strings.TrimSpace(item.Value)
					if tag != "" {
						tags = append(tags, tag)
					}
				}
			}
			meta.Tags = tags
		case yaml.ScalarNode:
			if tag := strings.TrimSpace(v.Value); tag != "" {
				meta.Tags = []string{tag}
			}
		}
	}

	return meta, nil
}

// ValidateRawFrontmatter checks that user-edited raw YAML is a valid mapping.
func ValidateRawFrontmatter(rawYAML string) error {
	if strings.TrimSpace(rawYAML) == "" {
		return nil
	}
	_, _, err := parseMappingNode(rawYAML)
	return err
}

// UpdateFrontmatter updates standard fields in-place inside the YAML AST so
// unknown keys, comments, and key ordering are preserved untouched.
func UpdateFrontmatter(existingYAML string, meta Metadata) (string, error) {
	mapping, doc, err := parseMappingNode(existingYAML)
	if err != nil {
		return "", err
	}

	setStringField(mapping, "title", meta.Title)
	setDateField(mapping, "date", meta.Date)
	setBoolField(mapping, "draft", meta.Draft)

	// Always preserve tags if already present or non-empty.
	if len(meta.Tags) > 0 || lookupNode(mapping, "tags") != nil {
		setTagsField(mapping, meta.Tags)
	}

	// Preserve description if already present or non-empty.
	if meta.Description != "" || lookupNode(mapping, "description") != nil {
		setStringField(mapping, "description", meta.Description)
	}

	return encodeYAMLNode(doc)
}

func encodeYAMLNode(doc *yaml.Node) (string, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return "", fmt.Errorf("encode YAML frontmatter: %w", err)
	}
	if err := enc.Close(); err != nil {
		return "", fmt.Errorf("close YAML encoder: %w", err)
	}
	return buf.String(), nil
}

func parseMappingNode(rawYAML string) (*yaml.Node, *yaml.Node, error) {
	var doc yaml.Node
	if strings.TrimSpace(rawYAML) != "" {
		if err := yaml.Unmarshal([]byte(rawYAML), &doc); err != nil {
			return nil, nil, fmt.Errorf("%w: %w", ErrInvalidFrontmatter, err)
		}
	}

	if doc.Kind == 0 || len(doc.Content) == 0 {
		mapping := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		doc = yaml.Node{
			Kind:    yaml.DocumentNode,
			Content: []*yaml.Node{mapping},
		}
		return mapping, &doc, nil
	}

	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, nil, fmt.Errorf("%w: frontmatter root must be a YAML mapping", ErrInvalidFrontmatter)
	}
	return root, &doc, nil
}

func lookupNode(mapping *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

func setStringField(mapping *yaml.Node, key, value string) {
	if existing := lookupNode(mapping, key); existing != nil {
		existing.Kind = yaml.ScalarNode
		existing.Tag = "!!str"
		existing.Value = value
		return
	}
	mapping.Content = append(mapping.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value},
	)
}

func setDateField(mapping *yaml.Node, key, value string) {
	clean := strings.TrimSpace(value)
	if existing := lookupNode(mapping, key); existing != nil {
		// If the user didn't change the calendar date of an existing full
		// timestamp (e.g. 2026-04-12T10:30:00Z), keep the original timestamp.
		if existing.Kind == yaml.ScalarNode && normalizeDate(existing.Value) == clean && clean != "" {
			return
		}
		existing.Kind = yaml.ScalarNode
		existing.Value = clean
		if isYYYYMMDD(clean) {
			existing.Tag = "!!timestamp"
			existing.Style = 0
		} else {
			existing.Tag = "!!str"
		}
		return
	}

	valNode := &yaml.Node{Kind: yaml.ScalarNode, Value: clean}
	if isYYYYMMDD(clean) {
		valNode.Tag = "!!timestamp"
	} else {
		valNode.Tag = "!!str"
	}
	mapping.Content = append(mapping.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		valNode,
	)
}

func setBoolField(mapping *yaml.Node, key string, value bool) {
	strVal := "false"
	if value {
		strVal = "true"
	}
	if existing := lookupNode(mapping, key); existing != nil {
		existing.Kind = yaml.ScalarNode
		existing.Tag = "!!bool"
		existing.Style = 0
		existing.Value = strVal
		return
	}
	mapping.Content = append(mapping.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strVal},
	)
}

func setTagsField(mapping *yaml.Node, tags []string) {
	clean := make([]string, 0, len(tags))
	for _, t := range tags {
		if trimmed := strings.TrimSpace(t); trimmed != "" {
			clean = append(clean, trimmed)
		}
	}

	seq := &yaml.Node{
		Kind: yaml.SequenceNode,
		Tag:  "!!seq",
	}
	if len(clean) == 0 {
		seq.Style = yaml.FlowStyle
	}
	for _, t := range clean {
		seq.Content = append(seq.Content, &yaml.Node{
			Kind:  yaml.ScalarNode,
			Tag:   "!!str",
			Value: t,
		})
	}

	if existing := lookupNode(mapping, "tags"); existing != nil {
		// Preserve flow vs block style if the user's file already had tags.
		if existing.Kind == yaml.SequenceNode && len(clean) > 0 {
			seq.Style = existing.Style
		}
		existing.Kind = seq.Kind
		existing.Tag = seq.Tag
		existing.Style = seq.Style
		existing.Value = ""
		existing.Content = seq.Content
		return
	}

	// Default new non-empty tags to compact flow style ([go, hugo]).
	seq.Style = yaml.FlowStyle
	mapping.Content = append(mapping.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "tags"},
		seq,
	)
}

func normalizeDate(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 10 && isYYYYMMDD(s[:10]) {
		return s[:10]
	}
	return s
}

func isYYYYMMDD(s string) bool {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return false
	}
	for i, ch := range s {
		if i == 4 || i == 7 {
			continue
		}
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}
