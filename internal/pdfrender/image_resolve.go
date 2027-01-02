package pdfrender

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func resolveImageElement(node PDFElementNode, fallbackWidth float64, searchDirs []string, deferResolution bool) (string, float64, float64, float64, float64, error) {
	if node == nil {
		return "", 0, 0, 0, 0, errors.New("image node cannot be nil")
	}
	source, ok := node.Attribute("src")
	if !ok || strings.TrimSpace(source) == "" {
		return "", 0, 0, 0, 0, errors.New("img missing src attribute")
	}
	var path string
	if deferResolution {
		path = strings.TrimSpace(source)
	} else if path, ok = ResolveImagePath(source, searchDirs); !ok {
		return "", 0, 0, 0, 0, fmt.Errorf("image not found: %s", source)
	}
	width := htmlLengthToFloat(node, "width")
	if width <= 0 {
		width = fallbackWidth
	}
	height := htmlLengthToFloat(node, "height")
	if height <= 0 {
		height = width
	}
	width, height = clampDimensionsProportional(
		width, height,
		htmlLengthToFloat(node, "maxWidth", "max-width"),
		htmlLengthToFloat(node, "maxHeight", "max-height"),
	)
	if width <= 0 || height <= 0 {
		return "", 0, 0, 0, 0, fmt.Errorf("img %q requires width/height or a positive fallback width", source)
	}
	return path, width, height, htmlLengthToFloat(node, "marginTop", "margin-top"), htmlLengthToFloat(node, "marginBottom", "margin-bottom"), nil
}

func clampDimensionsProportional(width, height, maxW, maxH float64) (float64, float64) {
	if width <= 0 || height <= 0 {
		return width, height
	}
	if maxW > 0 && width > maxW {
		scale := maxW / width
		width = maxW
		height *= scale
	}
	if maxH > 0 && height > maxH {
		scale := maxH / height
		height = maxH
		width *= scale
	}
	return width, height
}

// ResolveImagePath locates source in searchDirs and standard relative
// fallback directories on the host filesystem.
func ResolveImagePath(source string, searchDirs []string) (string, bool) {
	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		return "", false
	}
	candidates := imagePathCandidates(trimmed, searchDirs)
	seen := make(map[string]struct{}, len(candidates))
	for _, candidate := range candidates {
		candidate = filepath.Clean(candidate)
		if _, exists := seen[candidate]; exists {
			continue
		}
		seen[candidate] = struct{}{}
		if _, err := os.Stat(candidate); err == nil {
			return candidate, true
		}
	}
	return "", false
}

func imagePathCandidates(source string, searchDirs []string) []string {
	candidates := []string{source}
	if filepath.IsAbs(source) {
		return candidates
	}
	base := filepath.Base(source)
	for _, directory := range searchDirs {
		if directory = strings.TrimSpace(directory); directory != "" {
			candidates = append(candidates, filepath.Join(directory, source), filepath.Join(directory, base))
		}
	}
	for _, prefix := range []string{"resources", "..", "../resources", "../..", "../../resources"} {
		candidates = append(candidates, filepath.Join(prefix, source), filepath.Join(prefix, base))
	}
	return candidates
}

func imageTypeFromPath(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return "JPG"
	case ".gif":
		return "GIF"
	default:
		return "PNG"
	}
}
