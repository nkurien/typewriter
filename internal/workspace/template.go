package workspace

import (
	"os"
	"path/filepath"
	"strings"
)

// TemplateFilename is an optional dotfile placed at the root of a workspace
// (e.g. inside a separate work-log git repo) whose contents seed new entries.
const TemplateFilename = ".typewriter-template.md"

// resolveBodyTemplate returns the configured inline template if non-empty, or
// falls back to reading <rootDir>/.typewriter-template.md when present.
func resolveBodyTemplate(rootDir, configured string) string {
	if configured != "" {
		return strings.ReplaceAll(configured, "\r\n", "\n")
	}
	if rootDir == "" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(rootDir, TemplateFilename))
	if err != nil {
		return ""
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}
