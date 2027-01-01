package csspdf

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/otuschhoff/csspdf/internal/i18n"
)

func resolveI18nInput(locale string, input *RenderInput) (*i18n.I18n, error) {
	limits, err := normalizeRenderLimits(input.Limits)
	if err != nil {
		return nil, err
	}
	return resolveI18nInputContext(context.Background(), locale, input, limits)
}

func resolveI18nInputContext(ctx context.Context, locale string, input *RenderInput, limits RenderLimits) (*i18n.I18n, error) {
	i18nSource := input.I18nSource
	resolver := input.ResourceResolver
	if resolver == nil {
		resolver = TrustedFileResolver{}
	}
	if !i18nSource.IsSet() {
		resolved, err := detectBaseDirI18nSource(ctx, resolver, input.AssetBaseDir, limits.SourceBytes)
		if err != nil {
			return nil, err
		}
		i18nSource = resolved
	}
	if !i18nSource.IsSet() {
		inst, err := i18n.New(locale)
		if err != nil {
			return nil, fmt.Errorf("initialize default i18n for locale %q: %w", locale, err)
		}
		return inst, nil
	}
	var source map[string]any
	if err := i18nSource.decodeIntoContext(ctx, resolver, limits.SourceBytes, &source, "i18n", false); err != nil {
		return nil, err
	}
	inst, err := i18n.NewFromSource(locale, source)
	if err != nil {
		return nil, fmt.Errorf("initialize i18n for locale %q: %w", locale, err)
	}
	return inst, nil
}

func detectBaseDirI18nSource(ctx context.Context, resolver ResourceResolver, assetBaseDir string, maxBytes int64) (JSONSource, error) {
	baseDir := strings.TrimSpace(assetBaseDir)
	if baseDir == "" {
		return JSONSource{}, nil
	}
	candidate := filepath.Join(baseDir, "i18n.json")
	data, err := resolver.ReadFile(ctx, candidate, maxBytes)
	if err == nil {
		return JSONSource{Raw: data}, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return JSONSource{}, nil
	}
	return JSONSource{}, fmt.Errorf("read i18n resource %q: %w", candidate, err)
}
