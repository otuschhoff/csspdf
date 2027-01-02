package csspdf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	// Register GIF, JPEG, and PNG decoders for image.DecodeConfig dimension checks.
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/otuschhoff/csspdf/internal/pdfrender"
)

func resolveImageSearchDirs(input *RenderInput) []string {
	baseDir := strings.TrimSpace(input.AssetBaseDir)
	if baseDir == "" {
		return nil
	}
	return []string{
		filepath.Join(baseDir, "images"),
		filepath.Join(baseDir, "..", "images"),
	}
}

func boundedImageLoader(ctx context.Context, input *RenderInput, limits RenderLimits) pdfrender.ImageLoader {
	memo := make(map[string]pdfrender.ImageResource)
	base := strings.TrimSpace(input.AssetBaseDir)
	searchDirs := resolveImageSearchDirs(input)
	resolver := input.ResourceResolver
	return func(name string) (pdfrender.ImageResource, error) {
		key := strings.TrimSpace(name)
		if cached, ok := memo[key]; ok {
			return cached, nil
		}
		var (
			res pdfrender.ImageResource
			err error
		)
		if resolver != nil {
			candidates := []string{name, filepath.Join(base, "images", name), filepath.Join(base, "images", filepath.Base(name))}
			res, err = loadConfinedImageCandidates(ctx, resolver, limits, name, candidates)
		} else {
			res, err = loadTrustedBoundedImage(ctx, key, searchDirs, limits)
		}
		if err != nil {
			return pdfrender.ImageResource{}, err
		}
		memo[key] = res
		return res, nil
	}
}

func loadTrustedBoundedImage(ctx context.Context, name string, searchDirs []string, limits RenderLimits) (pdfrender.ImageResource, error) {
	resolvedPath, ok := pdfrender.ResolveImagePath(name, searchDirs)
	if !ok {
		return pdfrender.ImageResource{}, fmt.Errorf("image not found: %s", name)
	}
	data, err := (TrustedFileResolver{}).ReadFile(ctx, resolvedPath, limits.ImageBytes)
	if err != nil {
		return pdfrender.ImageResource{}, fmt.Errorf("load image resource %q: %w", resolvedPath, err)
	}
	return decodeConfinedImage(resolvedPath, data, limits.ImagePixels)
}

func loadConfinedImageCandidates(ctx context.Context, resolver ResourceResolver, limits RenderLimits, name string, candidates []string) (pdfrender.ImageResource, error) {
	var lastErr error
	seen := make(map[string]struct{}, len(candidates))
	for _, candidate := range candidates {
		cleaned := filepath.Clean(candidate)
		if _, dup := seen[cleaned]; dup {
			continue
		}
		seen[cleaned] = struct{}{}
		data, err := resolver.ReadFile(ctx, candidate, limits.ImageBytes)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return pdfrender.ImageResource{}, fmt.Errorf("load image resource %q: %w", candidate, err)
			}
			lastErr = err
			continue
		}
		return decodeConfinedImage(candidate, data, limits.ImagePixels)
	}
	return pdfrender.ImageResource{}, fmt.Errorf("image resource %q is unavailable: %w", name, lastErr)
}

func decodeConfinedImage(candidate string, data []byte, maxPixels int64) (pdfrender.ImageResource, error) {
	imageType, pixels, ok := supportedImageType(data)
	if !ok {
		return pdfrender.ImageResource{}, fmt.Errorf("image resource %q is not a supported PNG, JPEG, or GIF file", candidate)
	}
	if pixels > maxPixels {
		return pdfrender.ImageResource{}, &BudgetError{Stage: "decoded image pixels", Limit: maxPixels, Actual: pixels}
	}
	return pdfrender.ImageResource{Name: "confined:" + candidate, Type: imageType, Data: data}, nil
}

func supportedImageType(data []byte) (string, int64, bool) {
	var imageType string
	switch {
	case len(data) >= 8 && bytes.Equal(data[:8], []byte("\x89PNG\r\n\x1a\n")):
		imageType = "PNG"
	case len(data) >= 3 && bytes.Equal(data[:3], []byte{0xff, 0xd8, 0xff}):
		imageType = "JPG"
	case len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a"))):
		imageType = "GIF"
	default:
		return "", 0, false
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		return "", 0, false
	}
	width, height := int64(config.Width), int64(config.Height)
	if width > math.MaxInt64/height {
		return "", 0, false
	}
	return imageType, width * height, true
}
