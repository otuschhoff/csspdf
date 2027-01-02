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
	"slices"
	"strings"
	"sync"

	"github.com/otuschhoff/csspdf/internal/pdfrender"
)

const (
	defaultImageCacheMaxEntries = 64
	defaultImageCacheMaxBytes   = 32 << 20
	maxSingleCachedImageBytes   = defaultImageCacheMaxBytes / 4
	confinedCandidateCount      = 3

	pngSignature    = "\x89PNG\r\n\x1a\n"
	jpegSignature   = "\xff\xd8\xff"
	gif87aSignature = "GIF87a"
	gif89aSignature = "GIF89a"
)

type imageCacheKey struct {
	base      string
	name      string
	maxBytes  int64
	maxPixels int64
}

type inflightImageLoad struct {
	done chan struct{}
	res  pdfrender.ImageResource
	err  error
}

// imageResourceCache is a bounded, concurrency-safe circular FIFO cache of
// immutable decoded ImageResource entries shared across CompiledAssets renders.
// Concurrent cold loads for the same key coalesce into a single disk read and
// header decode with panic-safe inflight cleanup.
type imageResourceCache struct {
	mu         sync.RWMutex
	maxEntries int
	maxBytes   int64
	usedBytes  int64
	entries    map[imageCacheKey]pdfrender.ImageResource
	ring       []imageCacheKey
	head       int
	count      int
	inflightMu sync.Mutex
	inflight   map[imageCacheKey]*inflightImageLoad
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
		entries:    make(map[imageCacheKey]pdfrender.ImageResource),
		ring:       make([]imageCacheKey, maxEntries),
		inflight:   make(map[imageCacheKey]*inflightImageLoad),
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

func (c *imageResourceCache) get(key imageCacheKey) (pdfrender.ImageResource, bool) {
	if c == nil {
		return pdfrender.ImageResource{}, false
	}
	c.mu.RLock()
	res, ok := c.entries[key]
	c.mu.RUnlock()
	return res, ok
}

func (c *imageResourceCache) evictOldestLocked() {
	victim := c.ring[c.head]
	c.ring[c.head] = imageCacheKey{}
	c.head = (c.head + 1) % c.maxEntries
	c.count--
	if old, ok := c.entries[victim]; ok {
		c.usedBytes -= int64(len(old.Data))
		delete(c.entries, victim)
	}
}

func (c *imageResourceCache) put(key imageCacheKey, res pdfrender.ImageResource) {
	size := int64(len(res.Data))
	if c == nil || size <= 0 || size > maxSingleCachedImageBytes || size > c.maxBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if prev, exists := c.entries[key]; exists {
		c.usedBytes -= int64(len(prev.Data))
		for c.count > 0 && c.usedBytes+size > c.maxBytes {
			c.evictOldestLocked()
		}
		if _, stillPresent := c.entries[key]; stillPresent {
			c.entries[key] = res
			c.usedBytes += size
			return
		}
	}
	for c.count > 0 && (c.count >= c.maxEntries || c.usedBytes+size > c.maxBytes) {
		c.evictOldestLocked()
	}
	tail := (c.head + c.count) % c.maxEntries
	c.ring[tail] = key
	c.count++
	c.entries[key] = res
	c.usedBytes += size
}

func (c *imageResourceCache) loadOrFetch(ctx context.Context, key imageCacheKey, fetchFn func() (pdfrender.ImageResource, error)) (pdfrender.ImageResource, error) {
	if c == nil {
		return fetchFn()
	}
	if cached, ok := c.get(key); ok {
		return cached, nil
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return pdfrender.ImageResource{}, fmt.Errorf("load image resource %q: %w", key.name, err)
		}
	}
	c.inflightMu.Lock()
	if cached, ok := c.get(key); ok {
		c.inflightMu.Unlock()
		return cached, nil
	}
	if call, busy := c.inflight[key]; busy {
		c.inflightMu.Unlock()
		return waitInflightImageLoad(ctx, key.name, call)
	}
	call := &inflightImageLoad{done: make(chan struct{})}
	c.inflight[key] = call
	c.inflightMu.Unlock()

	return c.executeInflightImageLoad(key, call, fetchFn)
}

func waitInflightImageLoad(ctx context.Context, name string, call *inflightImageLoad) (pdfrender.ImageResource, error) {
	if ctx != nil {
		select {
		case <-call.done:
		case <-ctx.Done():
			return pdfrender.ImageResource{}, fmt.Errorf("load image resource %q: %w", name, ctx.Err())
		}
		if err := ctx.Err(); err != nil {
			return pdfrender.ImageResource{}, fmt.Errorf("load image resource %q: %w", name, err)
		}
	} else {
		<-call.done
	}
	return call.res, call.err
}

func (c *imageResourceCache) executeInflightImageLoad(key imageCacheKey, call *inflightImageLoad, fetchFn func() (pdfrender.ImageResource, error)) (pdfrender.ImageResource, error) {
	func() {
		defer func() {
			if r := recover(); r != nil {
				if panicErr, ok := r.(error); ok {
					call.err = fmt.Errorf("panic loading image resource %q: %w", key.name, panicErr)
				} else {
					call.err = fmt.Errorf("panic loading image resource %q: %v", key.name, r)
				}
			}
			c.inflightMu.Lock()
			delete(c.inflight, key)
			close(call.done)
			c.inflightMu.Unlock()
		}()
		call.res, call.err = fetchFn()
		if call.err == nil {
			c.put(key, call.res)
		}
	}()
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
		cacheKey := imageCacheKey{
			base:      base,
			name:      key,
			maxBytes:  limits.ImageBytes,
			maxPixels: limits.ImagePixels,
		}
		res, err := shared.loadOrFetch(ctx, cacheKey, func() (pdfrender.ImageResource, error) {
			fetchCtx := ctx
			if shared != nil && ctx != nil {
				fetchCtx = context.WithoutCancel(ctx)
			}
			if resolver != nil {
				candidates := [confinedCandidateCount]string{
					key,
					filepath.Join(base, "images", key),
					filepath.Join(base, "images", filepath.Base(key)),
				}
				return loadConfinedImageCandidates(fetchCtx, resolver, limits, key, candidates[:])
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
	var tried [confinedCandidateCount]string
	triedCount := 0
	for _, candidate := range candidates {
		cleaned := filepath.Clean(candidate)
		if slices.Contains(tried[:triedCount], cleaned) {
			continue
		}
		if triedCount < len(tried) {
			tried[triedCount] = cleaned
			triedCount++
		}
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
	if lastErr == nil {
		lastErr = os.ErrNotExist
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
	case len(data) >= len(pngSignature) && string(data[:len(pngSignature)]) == pngSignature:
		imageType = "PNG"
	case len(data) >= len(jpegSignature) && string(data[:len(jpegSignature)]) == jpegSignature:
		imageType = "JPG"
	case len(data) >= len(gif87aSignature) && (string(data[:len(gif87aSignature)]) == gif87aSignature || string(data[:len(gif89aSignature)]) == gif89aSignature):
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
