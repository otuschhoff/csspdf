package pdfdom

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"golang.org/x/net/html"

	tmpl "github.com/otuschhoff/csspdf/internal/templating"
)

func htmlNormaliseAttrKey(key string) string {
	if normalized, ok := normalizedHTMLAttributes[key]; ok {
		return normalized
	}
	return key
}

//nolint:gochecknoglobals // read-only HTML attribute lookup table on hot parsing path
var normalizedHTMLAttributes = map[string]string{
	"row-height-min": "rowHeightMin", "padding-top": "paddingTop", "padding-right": "paddingRight",
	"padding-bottom": "paddingBottom", "padding-left": "paddingLeft", "background-color": "backgroundColor",
	"border-width": "borderWidth", "border-style": "borderStyle", "border-color": "borderColor",
	"border-top": "borderTop", "border-right": "borderRight", "border-bottom": "borderBottom", "border-left": "borderLeft",
	"border-radius": "borderRadius", "border-collapse": "borderCollapse", "border-spacing": "borderSpacing",
	"vertical-align": "verticalAlign",
	"margin-top":     "marginTop", "margin-right": "marginRight", "margin-bottom": "marginBottom", "margin-left": "marginLeft",
	"max-width": "maxWidth", "max-height": "maxHeight",
	"line-height": "lineHeight", "text-decoration": "textDecoration", "text-transform": "textTransform", "letter-spacing": "letterSpacing",
	"justify-content": "justifyContent", "align-items": "alignItems",
	"break-before": "breakBefore", "break-after": "breakAfter", "break-inside": "breakInside",
	"white-space": "whiteSpace", "table-layout": "tableLayout",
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

const percentDivisor = 100.0

func applySpanFontAttribute(style *PDFTextStyle, attribute html.Attribute) (bool, error) {
	switch attribute.Key {
	case "font-style", "font-weight":
		return true, nil
	case "font-face":
		style.FontFace = attribute.Val
	case "font-size":
		value, ok := tmpl.ParseLengthValue(attribute.Val)
		if !ok || value <= 0 {
			return true, errors.New("font-size must be a positive finite length")
		}
		style.FontSize = value
	case "font-color":
		style.FontColor = attribute.Val
	case "align":
		style.Align = NormaliseTextAlign(attribute.Val)
	default:
		return applySpanTypographyAttribute(style, attribute)
	}
	return true, nil
}

func applySpanTypographyAttribute(style *PDFTextStyle, attribute html.Attribute) (bool, error) {
	switch attribute.Key {
	case "line-height", "lineHeight":
		return true, applySpanLineHeight(style, attribute.Val)
	case "text-decoration", "textDecoration":
		style.TextDecoration = strings.ToLower(strings.TrimSpace(attribute.Val))
	case "text-transform", "textTransform":
		style.TextTransform = strings.ToLower(strings.TrimSpace(attribute.Val))
	case "letter-spacing", "letterSpacing":
		return true, applySpanLetterSpacing(style, attribute.Val)
	default:
		return false, nil
	}
	return true, nil
}

func hasLengthUnitSuffix(raw string) bool {
	for _, suffix := range []string{"pt", "px", "mm", "cm", "in"} {
		if strings.HasSuffix(raw, suffix) {
			return true
		}
	}
	return false
}

func applySpanLineHeight(style *PDFTextStyle, raw string) error {
	trimmed := strings.TrimSpace(strings.ToLower(raw))
	if trimmed == "" || trimmed == "normal" {
		return nil
	}
	if pctRaw, isPct := strings.CutSuffix(trimmed, "%"); isPct {
		v, ok := tmpl.ParseLengthValue(pctRaw)
		if !ok || v <= 0 {
			return errors.New("line-height percentage must be a positive finite number")
		}
		style.LineHeight = v / percentDivisor
		style.LineHeightPt = 0
		return nil
	}
	value, ok := tmpl.ParseLengthValue(trimmed)
	if !ok || value <= 0 {
		return errors.New("line-height must be a positive finite number or length")
	}
	if hasLengthUnitSuffix(trimmed) {
		style.LineHeightPt = value
	} else {
		style.LineHeight = value
		style.LineHeightPt = 0
	}
	return nil
}

func applySpanLetterSpacing(style *PDFTextStyle, raw string) error {
	trimmed := strings.TrimSpace(strings.ToLower(raw))
	if trimmed == "" || trimmed == "normal" {
		style.LetterSpacing = 0
		style.LetterSpacingSet = true
		return nil
	}
	value, ok := tmpl.ParseLengthValue(trimmed)
	if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
		return errors.New("letter-spacing must be a finite length")
	}
	style.LetterSpacing = value
	style.LetterSpacingSet = true
	return nil
}

func applySpanBoxAttribute(style *PDFTextStyle, attribute html.Attribute) error {
	if handled, err := applySpanBorderAttribute(style, attribute); handled {
		return err
	}
	applySpanPaddingAttribute(style, attribute)
	return nil
}

func applySpanBorderAttribute(style *PDFTextStyle, attribute html.Attribute) (bool, error) {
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
			return true, errors.New("border-width must be a non-negative finite length")
		}
		style.BorderWidth = value
	case "border":
		applySpanBorder(style, attribute.Val)
	case "border-radius", "borderRadius":
		assignPositiveLength(attribute.Val, &style.BorderRadius)
	default:
		return false, nil
	}
	return true, nil
}

func applySpanPaddingAttribute(style *PDFTextStyle, attribute html.Attribute) {
	switch attribute.Key {
	case "padding":
		if top, right, bottom, left, ok := tmpl.ParseBoxShorthand(attribute.Val); ok {
			style.PaddingTop, style.PaddingRight, style.PaddingBottom, style.PaddingLeft = top, right, bottom, left
		}
	case "padding-top", "paddingTop":
		assignNonNegativeLength(attribute.Val, &style.PaddingTop)
	case "padding-right", "paddingRight":
		assignNonNegativeLength(attribute.Val, &style.PaddingRight)
	case "padding-bottom", "paddingBottom":
		assignNonNegativeLength(attribute.Val, &style.PaddingBottom)
	case "padding-left", "paddingLeft":
		assignNonNegativeLength(attribute.Val, &style.PaddingLeft)
	}
}

func assignPositiveLength(raw string, dst *float64) {
	if value, ok := tmpl.ParseLengthValue(raw); ok && value > 0 {
		*dst = value
	}
}

func assignNonNegativeLength(raw string, dst *float64) {
	if value, ok := tmpl.ParseLengthValue(raw); ok && value >= 0 {
		*dst = value
	}
}

func applySpanBorder(style *PDFTextStyle, value string) {
	width, widthSet, borderStyle, color := tmpl.ParseBorderShorthandWithWidth(value)
	if widthSet && width <= 0 {
		style.BorderWidth = 0
		style.BorderStyle = "none"
		return
	}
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
	return style == nil || *style == PDFTextStyle{}
}
