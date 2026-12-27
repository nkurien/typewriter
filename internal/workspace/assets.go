package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var allowedImageExts = map[string]bool{
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".gif":  true,
	".webp": true,
	".svg":  true,
	".avif": true,
}

// sanitiseImageFilename validates the image extension and returns a clean,
// collision-free filename inside targetDir.
func uniqueImageFilename(targetDir, originalName string) (string, error) {
	base := filepath.Base(strings.TrimSpace(originalName))
	ext := strings.ToLower(filepath.Ext(base))
	if !allowedImageExts[ext] {
		return "", fmt.Errorf("%w: %q (allowed: png, jpg, jpeg, gif, webp, svg, avif)", ErrUnsupportedAsset, ext)
	}

	stem := strings.TrimSuffix(base, filepath.Ext(base))
	cleanStem := Slugify(stem)
	if cleanStem == "untitled" {
		cleanStem = "image"
	}

	candidate := cleanStem + ext
	for n := 2; ; n++ {
		if _, err := os.Stat(filepath.Join(targetDir, candidate)); os.IsNotExist(err) {
			return candidate, nil
		}
		candidate = fmt.Sprintf("%s-%d%s", cleanStem, n, ext)
	}
}
