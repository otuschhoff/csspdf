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
	"sync"

	"github.com/otuschhoff/csspdf/internal/pdfrender"
)

const (
	defaultImageCacheMaxEntries = 64
	defaultImageCacheMaxBytes   = 32 << 20
	maxSingleCachedImageBytes   = defaultImageCacheMaxBytes / 4
)

type inflightImageLoad struct {
	done chan struct{}
	res  pdfrender.ImageResource
	err  error
}

// imageResourceCache is a bounded, concurrency-safe FIFO cache of immutable
// decoded ImageResource entries shared across CompiledAssets renders. Concurrent
// cold loads for the same key coalesce into a single disk read and header decode.
type imageResourceCache struct {
	mu         sync.RWMutex
	maxEntries int
	maxBytes   int64
	usedBytes  int64
	entries    map[string]pdfrender.ImageResource
	ring       []string
	inflightMu sync.Mutex
	inflight   map[string]*inflightImageLoad
}

func newImageResourceCache(maxEntries int, maxBytes int64) *imageResourceCache {
	if maxEntries <= 0 {
		maxEntries = defaultImageCacheMaxEntries
	}
	if maxBytes <= 0 {
		maxBytes = defaultImageCacheMaxBytes
	}
	return &imageResourceCache{
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
		entries:    make(map[string]pdfrender.ImageResource),
		inflight:   make(map[string]*inflightImageLoad),
	}
}

func newImageResourceCacheForResolver(resolver ResourceResolver) *imageResourceCache {
	switch resolver.(type) {
	case nil, TrustedFileResolver, ConfinedFileResolver:
		return newImageResourceCache(defaultImageCacheMaxEntries, defaultImageCacheMaxBytes)
	default:
		return nil
	}
}

func (c *imageResourceCache) get(key string) (pdfrender.ImageResource, bool) {
	if c == nil {
		return pdfrender.ImageResource{}, false
	}
	c.mu.RLock()
	res, ok := c.entries[key]
	c.mu.RUnlock()
	return res, ok
}

func (c *imageResourceCache) put(key string, res pdfrender.ImageResource) {
	size := int64(len(res.Data))
	if c == nil || size <= 0 || size > maxSingleCachedImageBytes || size > c.maxBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if prev, exists := c.entries[key]; exists {
		c.usedBytes += size - int64(len(prev.Data))
		c.entries[key] = res
		return
	}
	for len(c.ring) > 0 && (len(c.ring) >= c.maxEntries || c.usedBytes+size > c.maxBytes) {
		victim := c.ring[0]
		c.ring = c.ring[1:]
		if old, ok := c.entries[victim]; ok {
			c.usedBytes -= int64(len(old.Data))
			delete(c.entries, victim)
		}
	}
	c.entries[key] = res
	c.ring = append(c.ring, key)
	c.usedBytes += size
}

func (c *imageResourceCache) loadOrFetch(ctx context.Context, key string, fetchFn func() (pdfrender.ImageResource, error)) (pdfrender.ImageResource, error) {
	if c == nil {
		return fetchFn()
	}
	if cached, ok := c.get(key); ok {
		return cached, nil
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return pdfrender.ImageResource{}, fmt.Errorf("load image resource %q: %w", key, err)
		}
	}
	c.inflightMu.Lock()
	if cached, ok := c.get(key); ok {
		c.inflightMu.Unlock()
		return cached, nil
	}
	if call, busy := c.inflight[key]; busy {
		c.inflightMu.Unlock()
		if ctx != nil {
			select {
			case <-call.done:
			case <-ctx.Done():
				return pdfrender.ImageResource{}, fmt.Errorf("load image resource %q: %w", key, ctx.Err())
			}
		} else {
			<-call.done
		}
		return call.res, call.err
	}
	call := &inflightImageLoad{done: make(chan struct{})}
	c.inflight[key] = call
	c.inflightMu.Unlock()

	call.res, call.err = fetchFn()
	if call.err == nil {
		c.put(key, call.res)
	}
	c.inflightMu.Lock()
	delete(c.inflight, key)
	close(call.done)
	c.inflightMu.Unlock()
	return call.res, call.err
}

func (c *imageResourceCache) len() int {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	n := len(c.entries)
	c.mu.RUnlock()
	return n
}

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

func boundedImageLoaderWithCache(ctx context.Context, input *RenderInput, limits RenderLimits, shared *imageResourceCache) pdfrender.ImageLoader {
	memo := make(map[string]pdfrender.ImageResource)
	base := strings.TrimSpace(input.AssetBaseDir)
	searchDirs := resolveImageSearchDirs(input)
	resolver := input.ResourceResolver
	return func(name string) (pdfrender.ImageResource, error) {
		key := strings.TrimSpace(name)
		if cached, ok := memo[key]; ok {
			return cached, nil
		}
		res, err := shared.loadOrFetch(ctx, key, func() (pdfrender.ImageResource, error) {
			fetchCtx := ctx
			if shared != nil && ctx != nil {
				fetchCtx = context.WithoutCancel(ctx)
			}
			if resolver != nil {
				candidates := []string{name, filepath.Join(base, "images", name), filepath.Join(base, "images", filepath.Base(name))}
				return loadConfinedImageCandidates(fetchCtx, resolver, limits, name, candidates)
			}
			return loadTrustedBoundedImage(fetchCtx, key, searchDirs, limits)
		})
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
	imageType, imgW, imgH, pixels, ok := supportedImageType(data)
	if !ok {
		return pdfrender.ImageResource{}, fmt.Errorf("image resource %q is not a supported PNG, JPEG, or GIF file", candidate)
	}
	if pixels > maxPixels {
		return pdfrender.ImageResource{}, &BudgetError{Stage: "decoded image pixels", Limit: maxPixels, Actual: pixels}
	}
	return pdfrender.ImageResource{
		Name:            "confined:" + candidate,
		Type:            imageType,
		Data:            data,
		IntrinsicWidth:  imgW,
		IntrinsicHeight: imgH,
	}, nil
}

func supportedImageType(data []byte) (string, int, int, int64, bool) {
	var imageType string
	switch {
	case len(data) >= 8 && bytes.Equal(data[:8], []byte("\x89PNG\r\n\x1a\n")):
		imageType = "PNG"
	case len(data) >= 3 && bytes.Equal(data[:3], []byte{0xff, 0xd8, 0xff}):
		imageType = "JPG"
	case len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a"))):
		imageType = "GIF"
	default:
		return "", 0, 0, 0, false
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		return "", 0, 0, 0, false
	}
	width, height := int64(config.Width), int64(config.Height)
	if width > math.MaxInt64/height {
		return "", 0, 0, 0, false
	}
	return imageType, config.Width, config.Height, width * height, true
}
