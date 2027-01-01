package csspdf

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CSSLayerInput declares an unresolved stylesheet layer source.
type CSSLayerInput struct {
	Name     string
	Source   TextSource
	Optional bool
}

// HTMLLayerInput declares an unresolved HTML template layer source.
type HTMLLayerInput struct {
	Name     string
	Source   TextSource
	Optional bool
}

// Resolve resolves the layer source into a concrete HTMLLayer.
func (l HTMLLayerInput) Resolve(index int) (HTMLLayer, bool, error) {
	return l.resolve(context.Background(), TrustedFileResolver{}, 0, index)
}

func (l HTMLLayerInput) resolve(ctx context.Context, resolver ResourceResolver, maxBytes int64, index int) (HTMLLayer, bool, error) {
	name, html, skipped, err := resolveLayerSource(ctx, resolver, maxBytes, index, "HTML", l.Name, l.Source, l.Optional)
	if err != nil || skipped {
		return HTMLLayer{}, skipped, err
	}
	return HTMLLayer{Name: name, HTML: html, Optional: l.Optional}, false, nil
}

// Resolve resolves the layer source into a concrete CSSLayer.
func (l CSSLayerInput) Resolve(index int) (CSSLayer, bool, error) {
	return l.resolve(context.Background(), TrustedFileResolver{}, 0, index)
}

func (l CSSLayerInput) resolve(ctx context.Context, resolver ResourceResolver, maxBytes int64, index int) (CSSLayer, bool, error) {
	name, cssText, skipped, err := resolveLayerSource(ctx, resolver, maxBytes, index, "CSS", l.Name, l.Source, l.Optional)
	if err != nil || skipped {
		return CSSLayer{}, skipped, err
	}
	return CSSLayer{Name: name, CSS: cssText, Optional: l.Optional}, false, nil
}

func resolveLayerSource(ctx context.Context, resolver ResourceResolver, maxBytes int64, index int, kind, rawName string, source TextSource, optional bool) (string, string, bool, error) {
	name := strings.TrimSpace(rawName)
	if name == "" {
		name = fmt.Sprintf("layer-%d", index+1)
	}
	if !source.IsSet() {
		if optional {
			return "", "", true, nil
		}
		return "", "", false, fmt.Errorf("missing template %s layer source for %q", kind, name)
	}
	content, err := source.resolve(ctx, resolver, maxBytes, fmt.Sprintf("template %s layer %q", kind, name))
	if err != nil {
		if optional && errors.Is(err, os.ErrNotExist) {
			return "", "", true, nil
		}
		return "", "", false, err
	}
	return name, content, false, nil
}

// AssetInput resolves all render assets from flexible sources.
type AssetInput struct {
	HTML       TextSource
	HTMLLayers []HTMLLayerInput
	CSS        TextSource
	CSSLayers  []CSSLayerInput
	Flow       JSONSource
	SourceData JSONSource
}

// ResolveWithBaseDir resolves assets from baseDir defaults and allows
// per-asset overrides from the receiver.
//
// Defaults relative to baseDir:
//   - doc.html
//   - doc.css
//   - flow.json
//   - data.json
func (in AssetInput) ResolveWithBaseDir(baseDir string) (Assets, error) { //nolint:gocritic // public API value receiver preserved for compatibility
	baseDir = filepath.Clean(baseDir)
	flowPath := filepath.Join(baseDir, "flow.json")
	flowSource := JSONSource{}
	if stat, err := os.Stat(flowPath); err == nil && !stat.IsDir() {
		flowSource = JSONSource{FilePath: flowPath}
	}
	merged := AssetInput{
		HTML:       TextSource{FilePath: filepath.Join(baseDir, "doc.html")},
		HTMLLayers: nil,
		CSS:        TextSource{FilePath: filepath.Join(baseDir, "doc.css")},
		CSSLayers:  nil,
		Flow:       flowSource,
		SourceData: JSONSource{FilePath: filepath.Join(baseDir, "data.json")},
	}

	if in.HTML.IsSet() {
		merged.HTML = in.HTML
	}
	if len(in.HTMLLayers) > 0 {
		merged.HTMLLayers = append([]HTMLLayerInput(nil), in.HTMLLayers...)
	}
	if in.CSS.IsSet() {
		merged.CSS = in.CSS
	}
	if len(in.CSSLayers) > 0 {
		merged.CSSLayers = append([]CSSLayerInput(nil), in.CSSLayers...)
		if !in.CSS.IsSet() {
			merged.CSS = optionalFileTextSource(filepath.Join(baseDir, "doc.css"))
		}
	}
	if in.Flow.IsSet() {
		merged.Flow = in.Flow
	}
	if in.SourceData.IsSet() {
		merged.SourceData = in.SourceData
	}

	return merged.ResolveAssets()
}

func optionalFileTextSource(path string) TextSource {
	if stat, err := os.Stat(path); err == nil && !stat.IsDir() {
		return TextSource{FilePath: path}
	}
	return TextSource{}
}

// ResolveAssets resolves all configured asset sources into an Assets value.
func (in AssetInput) ResolveAssets() (Assets, error) { //nolint:gocritic // public API value receiver preserved for compatibility
	return resolveAssetInputContext(context.Background(), &in, TrustedFileResolver{}, 0)
}

func resolveAssetInputContext(ctx context.Context, in *AssetInput, resolver ResourceResolver, maxBytes int64) (Assets, error) {
	return (&assetInputResolver{resolver: resolver, maxBytes: maxBytes}).resolve(ctx, in)
}

func resolveLegacyCSSContext(ctx context.Context, resolver ResourceResolver, maxBytes int64, source TextSource, hasLayers bool) (string, error) {
	if source.IsSet() {
		return source.resolve(ctx, resolver, maxBytes, "template CSS")
	}
	if hasLayers {
		return "", nil
	}
	return source.resolve(ctx, resolver, maxBytes, "template CSS")
}
