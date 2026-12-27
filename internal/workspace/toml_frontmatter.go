package workspace

import (
	"fmt"
	"strconv"
	"strings"
)

type tomlEntry struct {
	key       string
	rawValue  string
	startLine int
	endLine   int // inclusive
}

// ParseTOMLMetadata extracts standard Hugo fields from top-level TOML frontmatter.
func ParseTOMLMetadata(rawTOML string) (Metadata, error) {
	meta := Metadata{
		Tags: []string{},
	}
	if strings.TrimSpace(rawTOML) == "" {
		return meta, nil
	}

	entries, _, err := scanTOMLTopLevel(rawTOML)
	if err != nil {
		return Metadata{}, err
	}

	for _, e := range entries {
		switch e.key {
		case "title":
			if s, err := parseTOMLString(e.rawValue); err == nil {
				meta.Title = s
			}
		case "description":
			if s, err := parseTOMLString(e.rawValue); err == nil {
				meta.Description = s
			}
		case "slug":
			if s, err := parseTOMLString(e.rawValue); err == nil {
				meta.URLSlug = strings.TrimSpace(s)
			}
		case "date":
			val := strings.TrimSpace(e.rawValue)
			if s, err := parseTOMLString(val); err == nil {
				val = s
			}
			meta.Date = normalizeDate(val)
		case "draft":
			meta.Draft = strings.EqualFold(strings.TrimSpace(e.rawValue), "true")
		case "tags":
			tags, err := parseTOMLStringArray(e.rawValue)
			if err == nil {
				meta.Tags = tags
			}
		}
	}

	return meta, nil
}

// ValidateRawTOMLFrontmatter checks basic TOML frontmatter syntax so malformed
// raw edits return ErrInvalidFrontmatter instead of corrupting the file.
func ValidateRawTOMLFrontmatter(rawTOML string) error {
	if strings.TrimSpace(rawTOML) == "" {
		return nil
	}
	_, _, err := scanTOMLTopLevel(rawTOML)
	return err
}

// UpdateTOMLFrontmatter updates standard fields in place inside TOML frontmatter,
// keeping unknown keys, [table] sections, and comments untouched.
func UpdateTOMLFrontmatter(existingTOML string, meta Metadata) (string, error) {
	clean := strings.ReplaceAll(existingTOML, "\r\n", "\n")
	clean = strings.TrimRight(clean, "\n")

	var lines []string
	if clean != "" {
		lines = strings.Split(clean, "\n")
	}

	entries, firstTableLine, err := scanTOMLTopLevel(clean)
	if err != nil {
		return "", err
	}

	byKey := make(map[string]tomlEntry, len(entries))
	for _, e := range entries {
		byKey[e.key] = e
	}

	replacements := make(map[int][]string)
	skipLines := make(map[int]bool)
	var toAppend []string

	setKey := func(key, formattedLine string, preserveExistingDate bool) {
		if existing, ok := byKey[key]; ok {
			if preserveExistingDate {
				rawVal := strings.TrimSpace(existing.rawValue)
				if s, err := parseTOMLString(rawVal); err == nil {
					rawVal = s
				}
				if normalizeDate(rawVal) == strings.TrimSpace(meta.Date) && strings.TrimSpace(meta.Date) != "" {
					return
				}
			}
			replacements[existing.startLine] = []string{formattedLine}
			for l := existing.startLine + 1; l <= existing.endLine; l++ {
				skipLines[l] = true
			}
			return
		}
		toAppend = append(toAppend, formattedLine)
	}

	setKey("title", "title = "+strconv.Quote(meta.Title), false)
	setKey("date", "date = "+formatTOMLDate(meta.Date), true)
	setKey("draft", fmt.Sprintf("draft = %t", meta.Draft), false)

	if len(meta.Tags) > 0 || hasTOMLKey(byKey, "tags") {
		setKey("tags", "tags = "+formatTOMLTags(meta.Tags), false)
	}
	if meta.Description != "" || hasTOMLKey(byKey, "description") {
		setKey("description", "description = "+strconv.Quote(meta.Description), false)
	}

	insertAt := len(lines)
	if firstTableLine >= 0 {
		insertAt = firstTableLine
	}

	out := make([]string, 0, len(lines)+len(toAppend))
	for i, line := range lines {
		if i == insertAt && len(toAppend) > 0 {
			out = append(out, toAppend...)
		}
		if skipLines[i] {
			continue
		}
		if rep, ok := replacements[i]; ok {
			out = append(out, rep...)
			continue
		}
		out = append(out, line)
	}
	if insertAt >= len(lines) && len(toAppend) > 0 {
		out = append(out, toAppend...)
	}

	if len(out) == 0 {
		return "", nil
	}
	return strings.Join(out, "\n") + "\n", nil
}

func hasTOMLKey(m map[string]tomlEntry, key string) bool {
	_, ok := m[key]
	return ok
}

func scanTOMLTopLevel(raw string) ([]tomlEntry, int, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, -1, nil
	}

	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	entries := make([]tomlEntry, 0)
	firstTableLine := -1

	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "[") {
			if !strings.HasSuffix(stripTOMLComment(trimmed), "]") {
				return nil, -1, fmt.Errorf("%w: invalid TOML table header on line %d", ErrInvalidFrontmatter, i+1)
			}
			firstTableLine = i
			break
		}

		eqIdx := strings.IndexByte(trimmed, '=')
		if eqIdx <= 0 {
			return nil, -1, fmt.Errorf("%w: expected key = value on line %d", ErrInvalidFrontmatter, i+1)
		}

		key := strings.TrimSpace(trimmed[:eqIdx])
		valPart := strings.TrimSpace(stripTOMLComment(trimmed[eqIdx+1:]))
		start := i
		end := i

		// Handle multi-line arrays like tags = [\n  "a",\n  "b"\n]
		if strings.HasPrefix(valPart, "[") {
			depth := bracketDelta(valPart)
			var combined strings.Builder
			combined.WriteString(valPart)
			for depth > 0 {
				i++
				if i >= len(lines) {
					return nil, -1, fmt.Errorf("%w: unclosed TOML array for %q", ErrInvalidFrontmatter, key)
				}
				end = i
				next := strings.TrimSpace(stripTOMLComment(lines[i]))
				combined.WriteByte(' ')
				combined.WriteString(next)
				depth += bracketDelta(next)
			}
			valPart = combined.String()
		} else if (strings.HasPrefix(valPart, `"`) && !hasClosingQuote(valPart, '"')) ||
			(strings.HasPrefix(valPart, "'") && !hasClosingQuote(valPart, '\'')) {
			return nil, -1, fmt.Errorf("%w: unclosed string for %q on line %d", ErrInvalidFrontmatter, key, start+1)
		}

		entries = append(entries, tomlEntry{
			key:       key,
			rawValue:  valPart,
			startLine: start,
			endLine:   end,
		})
	}

	return entries, firstTableLine, nil
}

func stripTOMLComment(s string) string {
	inDouble := false
	inSingle := false
	escaped := false

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && inDouble {
			escaped = true
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
		} else if ch == '\'' && !inDouble {
			inSingle = !inSingle
		} else if ch == '#' && !inDouble && !inSingle {
			return strings.TrimSpace(s[:i])
		}
	}
	return s
}

func bracketDelta(s string) int {
	delta := 0
	inDouble := false
	inSingle := false
	escaped := false

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && inDouble {
			escaped = true
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
		} else if ch == '\'' && !inDouble {
			inSingle = !inSingle
		} else if !inDouble && !inSingle {
			switch ch {
			case '[':
				delta++
			case ']':
				delta--
			}
		}
	}
	return delta
}

func hasClosingQuote(s string, quote byte) bool {
	if len(s) < 2 || s[0] != quote {
		return false
	}
	escaped := false
	for i := 1; i < len(s); i++ {
		if escaped {
			escaped = false
			continue
		}
		if quote == '"' && s[i] == '\\' {
			escaped = true
			continue
		}
		if s[i] == quote {
			return i == len(s)-1
		}
	}
	return false
}

func parseTOMLString(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) >= 2 && trimmed[0] == '\'' && trimmed[len(trimmed)-1] == '\'' {
		return trimmed[1 : len(trimmed)-1], nil
	}
	if len(trimmed) >= 2 && trimmed[0] == '"' && trimmed[len(trimmed)-1] == '"' {
		return strconv.Unquote(trimmed)
	}
	return "", fmt.Errorf("not a quoted TOML string: %q", raw)
}

func parseTOMLStringArray(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "[") || !strings.HasSuffix(trimmed, "]") {
		return nil, fmt.Errorf("not a TOML array: %q", raw)
	}
	inner := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
	if inner == "" {
		return []string{}, nil
	}

	var (
		items    []string
		cur      strings.Builder
		inDouble bool
		inSingle bool
		escaped  bool
	)

	flush := func() {
		token := strings.TrimSpace(cur.String())
		cur.Reset()
		if token == "" {
			return
		}
		if s, err := parseTOMLString(token); err == nil {
			if clean := strings.TrimSpace(s); clean != "" {
				items = append(items, clean)
			}
		}
	}

	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' && inDouble {
			cur.WriteByte(ch)
			escaped = true
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			cur.WriteByte(ch)
		} else if ch == '\'' && !inDouble {
			inSingle = !inSingle
			cur.WriteByte(ch)
		} else if ch == ',' && !inDouble && !inSingle {
			flush()
		} else {
			cur.WriteByte(ch)
		}
	}
	flush()

	if items == nil {
		return []string{}, nil
	}
	return items, nil
}

func formatTOMLDate(date string) string {
	clean := strings.TrimSpace(date)
	if isYYYYMMDD(clean) {
		return clean
	}
	return strconv.Quote(clean)
}

func formatTOMLTags(tags []string) string {
	clean := make([]string, 0, len(tags))
	for _, t := range tags {
		if trimmed := strings.TrimSpace(t); trimmed != "" {
			clean = append(clean, strconv.Quote(trimmed))
		}
	}
	return "[" + strings.Join(clean, ", ") + "]"
}
