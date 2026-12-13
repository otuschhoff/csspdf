package pdfdom

import (
	"fmt"
	"math"
	"strings"

	"golang.org/x/net/html"

	tmpl "github.com/otuschhoff/csspdf/internal/templating"
)

func htmlNormaliseAttrKey(key string) string {
	switch key {
	case "row-height-min":
		return "rowHeightMin"
	case "padding-top":
		return "paddingTop"
	case "padding-right":
		return "paddingRight"
	case "padding-bottom":
		return "paddingBottom"
	case "padding-left":
		return "paddingLeft"
	case "background-color":
		return "backgroundColor"
	case "border-width":
		return "borderWidth"
	case "border-style":
		return "borderStyle"
	case "border-color":
		return "borderColor"
	case "margin-top":
		return "marginTop"
	case "margin-bottom":
		return "marginBottom"
	case "break-before":
		return "breakBefore"
	case "break-after":
		return "breakAfter"
	case "white-space":
		return "whiteSpace"
	case "table-layout":
		return "tableLayout"
	default:
		return key
	}
}

func htmlBuildSpan(n *html.Node, options ParseOptions) (*PDFTextNode, error) {
	style := &PDFTextStyle{}
	fontState := spanFontState{}
	for _, attribute := range n.Attr {
		handled, err := applySpanFontAttribute(style, attribute)
		if err != nil {
			if handleErr := handleInvalidSpanAttribute(options, attribute, err); handleErr != nil {
				return nil, handleErr
			}
			continue
		}
		if handled {
			fontState.capture(attribute)
			continue
		}
		if err = applySpanBoxAttribute(style, attribute); err != nil {
			if handleErr := handleInvalidSpanAttribute(options, attribute, err); handleErr != nil {
				return nil, handleErr
			}
		}
	}
	if fontState.set {
		style.FontStyle = htmlNormaliseFontStyle(fontState.style + " " + fontState.weight)
		style.FontStyleSet = true
	}
	if emptyTextStyle(style) {
		style = nil
	}
	return &PDFTextNode{Text: tmpl.CollectText(n), Style: style}, nil
}

type spanFontState struct {
	style  string
	weight string
	set    bool
}

func (state *spanFontState) capture(attribute html.Attribute) {
	switch attribute.Key {
	case "font-style":
		state.style = attribute.Val
		state.set = true
	case "font-weight":
		state.weight = attribute.Val
		state.set = true
	}
}

func handleInvalidSpanAttribute(options ParseOptions, attribute html.Attribute, cause error) error {
	err := fmt.Errorf("invalid span attribute %s=%q: %w", attribute.Key, attribute.Val, cause)
	if !options.AllowInvalidSpanAttributes {
		return err
	}
	if options.Warnf != nil {
		options.Warnf("ignored %v", err)
	}
	return nil
}

func applySpanFontAttribute(style *PDFTextStyle, attribute html.Attribute) (bool, error) {
	switch attribute.Key {
	case "font-style", "font-weight":
		return true, nil
	case "font-face":
		style.FontFace = attribute.Val
	case "font-size":
		value, ok := tmpl.ParseLengthValue(attribute.Val)
		if !ok || math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
			return true, fmt.Errorf("font-size must be a positive finite length")
		}
		style.FontSize = value
	case "font-color":
		style.FontColor = attribute.Val
	case "align":
		style.Align = htmlNormaliseTextAlign(attribute.Val)
	default:
		return false, nil
	}
	return true, nil
}

func applySpanBoxAttribute(style *PDFTextStyle, attribute html.Attribute) error {
	switch attribute.Key {
	case "background-color", "backgroundColor":
		style.BackgroundColor = strings.TrimSpace(attribute.Val)
	case "border-color", "borderColor":
		style.BorderColor = strings.TrimSpace(attribute.Val)
	case "border-style", "borderStyle":
		style.BorderStyle = strings.ToLower(strings.TrimSpace(attribute.Val))
	case "border-width", "borderWidth":
		value, ok := tmpl.ParseLengthValue(attribute.Val)
		if !ok || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			return fmt.Errorf("border-width must be a non-negative finite length")
		}
		style.BorderWidth = value
	case "border":
		applySpanBorder(style, attribute.Val)
	}
	return nil
}

func applySpanBorder(style *PDFTextStyle, value string) {
	width, borderStyle, color := tmpl.ParseBorderShorthand(value)
	if width > 0 {
		style.BorderWidth = width
	}
	if borderStyle != "" {
		style.BorderStyle = borderStyle
	}
	if color != "" {
		style.BorderColor = color
	}
}

func emptyTextStyle(style *PDFTextStyle) bool {
	return style.FontFace == "" && style.FontStyle == "" && style.FontSize == 0 && style.FontColor == "" &&
		style.Align == "" && style.LineHeight == 0 && style.BackgroundColor == "" && style.BorderColor == "" &&
		style.BorderStyle == "" && style.BorderWidth == 0 && !style.FontStyleSet
}
