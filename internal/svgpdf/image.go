package svgpdf

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	// Register GIF, JPEG, and PNG decoders for image.DecodeConfig dimension checks.
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"strings"

	"github.com/otuschhoff/gofpdf"
)

func (r *renderer) renderImage(node *Node, style *renderStyle, refW, refH float64) error {
	if style.hidden {
		return nil
	}
	w, okW := resolveSVGImageDim(node.Attrs["width"], refW, 0)
	h, okH := resolveSVGImageDim(node.Attrs["height"], refH, 0)
	if (node.Attrs["width"] != "" && (!okW || w <= 0)) || (node.Attrs["height"] != "" && (!okH || h <= 0)) {
		return nil
	}
	res, cfg, ok, err := r.resolveImageResource(node.href())
	if err != nil || !ok {
		return err
	}
	if node.Attrs["width"] == "" {
		w = float64(cfg.Width)
	}
	if node.Attrs["height"] == "" {
		h = float64(cfg.Height)
	}
	if w <= 0 || h <= 0 {
		return nil
	}

	x, _ := parseUserCoord(node.Attrs["x"], refW)
	y, _ := parseUserCoord(node.Attrs["y"], refH)

	par := parsePreserveAspectRatio(node.Attrs["preserveaspectratio"])
	dx, dy, dw, dh := fitImageToBox(x, y, w, h, float64(cfg.Width), float64(cfg.Height), par)

	r.tpl.ClipRect(x, y, w, h, false)
	defer r.tpl.ClipEnd()

	if style.opacity < opaqueAlphaThreshold {
		r.tpl.TransformBegin()
		r.tpl.SetAlpha(style.opacity, blendModeNormal)
		defer r.tpl.TransformEnd()
	}

	imgName := svgImageResourceKey(res)
	opts := gofpdf.ImageOptions{ImageType: res.Type}
	if r.tpl.GetImageInfo(imgName) == nil {
		r.tpl.RegisterImageOptionsReader(imgName, opts, bytes.NewReader(res.Data))
	}
	r.tpl.ImageOptions(imgName, dx, dy, dw, dh, false, opts, 0, "")
	return nil
}

func svgImageResourceKey(res ImageResource) string {
	if res.Name != "" && res.Name != "data-uri" {
		return "svgimg:" + res.Name
	}
	sum := sha256.Sum256(res.Data)
	return "svgimg:data:" + hex.EncodeToString(sum[:8])
}

func (r *renderer) resolveImageResource(href string) (ImageResource, image.Config, bool, error) {
	if href == "" {
		return ImageResource{}, image.Config{}, false, nil
	}
	res, ok, err := r.loadSVGImage(href)
	if err != nil || !ok {
		return ImageResource{}, image.Config{}, false, err
	}
	var cfg image.Config
	if res.Width > 0 && res.Height > 0 {
		cfg = image.Config{Width: res.Width, Height: res.Height}
	} else {
		var decErr error
		cfg, _, decErr = image.DecodeConfig(bytes.NewReader(res.Data))
		if decErr != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			r.warnf("svg <image> could not decode dimensions for %q", res.Name)
			return ImageResource{}, image.Config{}, false, nil //nolint:nilerr // undecodable SVG <image> warns and is skipped without aborting the document
		}
	}
	if err := checkImagePixelBudget(cfg, res.Name, r.limits.MaxImagePixels); err != nil {
		return ImageResource{}, image.Config{}, false, err
	}
	return res, cfg, true, nil
}

func checkImagePixelBudget(cfg image.Config, name string, maxPixels int64) error {
	if maxPixels <= 0 {
		return nil
	}
	w, h := int64(cfg.Width), int64(cfg.Height)
	if w > math.MaxInt64/h {
		return fmt.Errorf("svg image %q dimensions overflow pixel budget", name)
	}
	if pixels := w * h; pixels > maxPixels {
		return fmt.Errorf("svg image %q exceeds max pixels (%d > %d)", name, pixels, maxPixels)
	}
	return nil
}

func resolveSVGImageDim(raw string, ref, fallback float64) (float64, bool) {
	if strings.TrimSpace(raw) == "" {
		return fallback, true
	}
	return parseUserCoord(raw, ref)
}

func (r *renderer) loadSVGImage(href string) (ImageResource, bool, error) {
	lower := strings.ToLower(strings.TrimSpace(href))
	if strings.HasPrefix(lower, "data:") {
		res, err := decodeDataURIImage(href, r.limits.MaxImageBytes)
		if err != nil {
			r.warnf("svg <image> data URI ignored: %v", err)
			return ImageResource{}, false, nil
		}
		return res, true, nil
	}
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "file://") {
		r.warnf("svg <image> external href %q blocked", href)
		return ImageResource{}, false, nil
	}
	if r.opts.ImageLoader == nil {
		r.warnf("svg <image> href %q ignored (no ImageLoader configured)", href)
		return ImageResource{}, false, nil
	}
	res, err := r.opts.ImageLoader(href)
	if err != nil {
		return ImageResource{}, false, fmt.Errorf("load svg image %q: %w", href, err)
	}
	if r.limits.MaxImageBytes > 0 && int64(len(res.Data)) > r.limits.MaxImageBytes {
		return ImageResource{}, false, fmt.Errorf("svg image %q exceeds max bytes (%d > %d)", href, len(res.Data), r.limits.MaxImageBytes)
	}
	return res, true, nil
}

func decodeDataURIImage(uri string, maxBytes int64) (ImageResource, error) {
	const dataPrefix = "data:"
	trimmed := strings.TrimSpace(uri)
	if len(trimmed) < len(dataPrefix) || !strings.EqualFold(trimmed[:len(dataPrefix)], dataPrefix) {
		return ImageResource{}, errors.New("malformed data URI")
	}
	comma := strings.IndexByte(trimmed, ',')
	if comma < len(dataPrefix) {
		return ImageResource{}, errors.New("malformed data URI")
	}
	meta := strings.ToLower(trimmed[len(dataPrefix):comma])
	if !strings.Contains(meta, ";base64") {
		return ImageResource{}, errors.New("only base64 data URI images are supported")
	}
	payload := strings.TrimSpace(trimmed[comma+1:])
	if maxBytes > 0 && int64(base64.StdEncoding.DecodedLen(len(payload))) > maxBytes {
		return ImageResource{}, fmt.Errorf("data URI image exceeds limit %d bytes", maxBytes)
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return ImageResource{}, fmt.Errorf("decode base64 image: %w", err)
	}
	imgType, ok := sniffImageType(data)
	if !ok {
		return ImageResource{}, errors.New("unsupported image format (must be PNG, JPEG, or GIF)")
	}
	return ImageResource{Name: "data-uri", Type: imgType, Data: data}, nil
}

func sniffImageType(data []byte) (string, bool) {
	switch {
	case len(data) >= 8 && bytes.Equal(data[:8], []byte("\x89PNG\r\n\x1a\n")):
		return "PNG", true
	case len(data) >= 3 && bytes.Equal(data[:3], []byte{0xff, 0xd8, 0xff}):
		return "JPG", true
	case len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a"))):
		return "GIF", true
	default:
		return "", false
	}
}

func fitImageToBox(x, y, w, h, imgW, imgH float64, par PreserveAspectRatio) (float64, float64, float64, float64) {
	if strings.EqualFold(par.Align, svgValueNone) || imgW <= 0 || imgH <= 0 {
		return x, y, w, h
	}
	sx := w / imgW
	sy := h / imgH
	scale := math.Min(sx, sy)
	if par.Slice {
		scale = math.Max(sx, sy)
	}
	dw := imgW * scale
	dh := imgH * scale
	ax, ay := aspectAlignFactors(par.Align)
	return x + (w-dw)*ax, y + (h-dh)*ay, dw, dh
}
