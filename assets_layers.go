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

// Validate verifies that resolved HTML, CSS, and flow configuration are valid.
func (a Assets) Validate() error {
	if _, err := effectiveTemplateHTML(a); err != nil {
		return err
	}
	if _, err := effectiveTemplateCSS(a); err != nil {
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
