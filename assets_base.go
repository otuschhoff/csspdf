package csspdf

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func resolveRenderAssetsContext(ctx context.Context, input *RenderInput, limits RenderLimits) (Assets, error) {
	resolver := input.ResourceResolver
	if resolver == nil {
		resolver = TrustedFileResolver{}
	}
	if baseDir := strings.TrimSpace(input.AssetBaseDir); baseDir != "" {
		overrides := input.AssetInput
		if overrides == nil {
			overrides = &AssetInput{}
		}
		return resolveAssetInputWithBaseContext(ctx, overrides, baseDir, resolver, limits.SourceBytes)
	}
	if input.AssetInput != nil {
		return resolveAssetInputContext(ctx, input.AssetInput, resolver, limits.SourceBytes)
	}
	assets := input.Assets
	assets.Flow = cloneFlow(input.Assets.Flow)
	if _, err := effectiveTemplateHTMLLength(assets); err != nil {
		return Assets{}, err
	}
	if err := applyFlowDefaults(&assets.Flow, templateSourcesInRenderOrder(assets)); err != nil {
		return Assets{}, err
	}
	if err := assets.Validate(); err != nil {
		return Assets{}, err
	}
	return assets, nil
}

func resolveAssetInputWithBaseContext(ctx context.Context, input *AssetInput, baseDir string, resolver ResourceResolver, maxBytes int64) (Assets, error) {
	defaultSource := func(name string) TextSource { return TextSource{FilePath: filepath.Join(baseDir, name)} }
	merged := AssetInput{HTML: defaultSource("doc.html"), CSS: defaultSource("doc.css"), SourceData: JSONSource{FilePath: filepath.Join(baseDir, "data.json")}}
	flowName := filepath.Join(baseDir, "flow.json")
	if data, err := resolver.ReadFile(ctx, flowName, maxBytes); err == nil {
		merged.Flow = JSONSource{Raw: data}
	} else if !errors.Is(err, os.ErrNotExist) {
		return Assets{}, fmt.Errorf("failed to inspect optional flow resource %q: %w", flowName, err)
	}
	applyAssetOverrides(&merged, input)
	if len(input.HTMLLayers) > 0 && !input.HTML.IsSet() {
		src, err := resolveOptionalBaseTextSource(ctx, resolver, filepath.Join(baseDir, "doc.html"), "HTML", maxBytes)
		if err != nil {
			return Assets{}, err
		}
		merged.HTML = src
	}
	if len(input.CSSLayers) > 0 && !input.CSS.IsSet() {
		src, err := resolveOptionalBaseTextSource(ctx, resolver, filepath.Join(baseDir, "doc.css"), "CSS", maxBytes)
		if err != nil {
			return Assets{}, err
		}
		merged.CSS = src
	}
	return resolveAssetInputContext(ctx, &merged, resolver, maxBytes)
}

func resolveOptionalBaseTextSource(ctx context.Context, resolver ResourceResolver, path, kind string, maxBytes int64) (TextSource, error) {
	data, err := resolver.ReadFile(ctx, path, maxBytes)
	if err == nil {
		return TextSource{Raw: data}, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return TextSource{}, nil
	}
	return TextSource{}, fmt.Errorf("failed to inspect optional %s resource %q: %w", kind, path, err)
}

func applyAssetOverrides(merged, input *AssetInput) {
	if input.HTML.IsSet() {
		merged.HTML = input.HTML
	}
	if len(input.HTMLLayers) > 0 {
		merged.HTMLLayers = append([]HTMLLayerInput(nil), input.HTMLLayers...)
	}
	if input.CSS.IsSet() {
		merged.CSS = input.CSS
	}
	if len(input.CSSLayers) > 0 {
		merged.CSSLayers = append([]CSSLayerInput(nil), input.CSSLayers...)
	}
	if input.Flow.IsSet() {
		merged.Flow = input.Flow
	}
	if input.SourceData.IsSet() {
		merged.SourceData = input.SourceData
	}
}
