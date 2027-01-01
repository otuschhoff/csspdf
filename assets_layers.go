package csspdf

import (
	"errors"
	"strings"
)

func effectiveTemplateHTML(assets Assets) (string, error) {
	return composeTemplateHTML(assets.HTMLLayers, assets.HTML)
}

func composeTemplateHTML(layers []HTMLLayer, legacyHTML string) (string, error) {
	parts := make([]string, 0, len(layers))
	for _, layer := range layers {
		parts = append(parts, layer.HTML)
	}
	return composeTemplateParts(parts, legacyHTML, "HTML")
}

func effectiveTemplateCSS(assets Assets) (string, error) {
	return composeTemplateCSS(assets.CSSLayers, assets.CSS)
}

func composeTemplateCSS(layers []CSSLayer, legacyCSS string) (string, error) {
	parts := make([]string, 0, len(layers))
	for _, layer := range layers {
		parts = append(parts, layer.CSS)
	}
	return composeTemplateParts(parts, legacyCSS, "CSS")
}

func composeTemplateParts(parts []string, legacy, kind string) (string, error) {
	var b strings.Builder

	appendPart := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(trimmed)
		if !strings.HasSuffix(trimmed, "\n") {
			b.WriteByte('\n')
		}
	}

	for _, part := range parts {
		appendPart(part)
	}
	appendPart(legacy)

	composed := strings.TrimSpace(b.String())
	if composed == "" {
		return "", errors.New("template " + kind + " must not be empty")
	}
	return composed, nil
}
