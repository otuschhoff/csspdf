package csspdf

import (
	"errors"
	"strings"
)

const composedLayerSeparator = "\n\n"

func effectiveTemplateHTML(assets Assets) (string, error) {
	return composeTemplateHTML(assets.HTMLLayers, assets.HTML)
}

func effectiveTemplateHTMLLength(assets Assets) (int64, error) {
	return composeTemplateHTMLLength(assets.HTMLLayers, assets.HTML)
}

func composeTemplateHTML(layers []HTMLLayer, legacyHTML string) (string, error) {
	totalLen, count, firstTrimmed := measureHTMLLayers(layers, legacyHTML)
	if count == 0 {
		return "", errors.New("template HTML must not be empty")
	}
	if count == 1 {
		return firstTrimmed, nil
	}
	var b strings.Builder
	b.Grow(totalLen)
	for _, layer := range layers {
		appendComposedPart(&b, layer.HTML)
	}
	appendComposedPart(&b, legacyHTML)
	return b.String(), nil
}

func composeTemplateHTMLLength(layers []HTMLLayer, legacyHTML string) (int64, error) {
	totalLen, count, _ := measureHTMLLayers(layers, legacyHTML)
	if count == 0 {
		return 0, errors.New("template HTML must not be empty")
	}
	return int64(totalLen), nil
}

func effectiveTemplateCSS(assets Assets) (string, error) {
	return composeTemplateCSS(assets.CSSLayers, assets.CSS)
}

func effectiveTemplateCSSLength(assets Assets) (int64, error) {
	totalLen, count, _ := measureCSSLayers(assets.CSSLayers, assets.CSS)
	if count == 0 {
		return 0, errors.New("template CSS must not be empty")
	}
	return int64(totalLen), nil
}

func composeTemplateCSS(layers []CSSLayer, legacyCSS string) (string, error) {
	totalLen, count, firstTrimmed := measureCSSLayers(layers, legacyCSS)
	if count == 0 {
		return "", errors.New("template CSS must not be empty")
	}
	if count == 1 {
		return firstTrimmed, nil
	}
	var b strings.Builder
	b.Grow(totalLen)
	for _, layer := range layers {
		appendComposedPart(&b, layer.CSS)
	}
	appendComposedPart(&b, legacyCSS)
	return b.String(), nil
}

func measureHTMLLayers(layers []HTMLLayer, legacy string) (int, int, string) {
	totalLen, count := 0, 0
	var first string
	for _, layer := range layers {
		accumulateComposedPart(layer.HTML, &totalLen, &count, &first)
	}
	accumulateComposedPart(legacy, &totalLen, &count, &first)
	return totalLen, count, first
}

func measureCSSLayers(layers []CSSLayer, legacy string) (int, int, string) {
	totalLen, count := 0, 0
	var first string
	for _, layer := range layers {
		accumulateComposedPart(layer.CSS, &totalLen, &count, &first)
	}
	accumulateComposedPart(legacy, &totalLen, &count, &first)
	return totalLen, count, first
}

func accumulateComposedPart(raw string, totalLen, count *int, first *string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return
	}
	if *count == 0 {
		*first = trimmed
	} else {
		*totalLen += len(composedLayerSeparator)
	}
	*totalLen += len(trimmed)
	*count++
}

func appendComposedPart(b *strings.Builder, raw string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return
	}
	if b.Len() > 0 {
		b.WriteString(composedLayerSeparator)
	}
	b.WriteString(trimmed)
}

// Validate verifies that resolved HTML, CSS, and flow configuration are valid.
func (a Assets) Validate() error {
	if _, err := effectiveTemplateHTMLLength(a); err != nil {
		return err
	}
	if _, err := effectiveTemplateCSSLength(a); err != nil {
		return err
	}
	if err := a.Flow.Validate(); err != nil {
		return err
	}
	return nil
}

func templateSourcesInRenderOrder(assets Assets) []string {
	sources := make([]string, 0, len(assets.HTMLLayers)+1)
	for _, layer := range assets.HTMLLayers {
		if strings.TrimSpace(layer.HTML) == "" {
			continue
		}
		sources = append(sources, layer.HTML)
	}
	if strings.TrimSpace(assets.HTML) != "" {
		sources = append(sources, assets.HTML)
	}
	return sources
}
