package pdfdom

import "strings"

const (
	tagDiv         = "div"
	tagSpan        = "span"
	tagImg         = "img"
	tagSVG         = "svg"
	tagUseTemplate = "use-template"

	defaultH1FontSize = 20
	defaultH2FontSize = 16
	defaultH3FontSize = 12
	defaultLineHeight = 1.2
)

// TextAlign controls horizontal text alignment inside a bounding box.
type TextAlign string

const (
	TextAlignLeft   TextAlign = "left"
	TextAlignCenter TextAlign = "center"
	TextAlignRight  TextAlign = "right"
)

// NormaliseTextAlign maps CSS/HTML alignment keywords and short codes
// ("l", "c", "r") to a canonical TextAlign value.
func NormaliseTextAlign(value string) TextAlign {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "left", "l":
		return TextAlignLeft
	case "center", "c":
		return TextAlignCenter
	case "right", "r":
		return TextAlignRight
	default:
		return TextAlign(value)
	}
}

// TextFitMode controls how text behaves inside a constrained width/height.
type TextFitMode string

const (
	TextFitWrap TextFitMode = "wrap"
	TextFitClip TextFitMode = "clip"
)

// PDFTextStyle defines text styling and supports inheritance.
type PDFTextStyle struct {
	FontFace         string
	FontStyle        string
	FontStyleSet     bool
	FontSize         float64
	FontColor        string
	Align            TextAlign
	LineHeight       float64
	LineHeightPt     float64
	TextDecoration   string
	TextTransform    string
	LetterSpacing    float64
	LetterSpacingSet bool
	BackgroundColor  string
	BorderColor      string
	BorderStyle      string
	BorderWidth      float64
	BorderRadius     float64
	PaddingTop       float64
	PaddingRight     float64
	PaddingBottom    float64
	PaddingLeft      float64
}

// Merge returns a style where missing values from override are inherited from base.
func (base PDFTextStyle) Merge(override *PDFTextStyle) PDFTextStyle {
	res := base
	if override == nil {
		return res.withDefaults()
	}
	mergeTextTypography(&res, override)
	mergeTextBoxStyle(&res, override)
	return res.withDefaults()
}

func mergeTextTypography(dst, src *PDFTextStyle) {
	if src.FontFace != "" {
		dst.FontFace = src.FontFace
	}
	if src.FontStyleSet {
		dst.FontStyle = src.FontStyle
		dst.FontStyleSet = true
	}
	if src.FontSize > 0 {
		dst.FontSize = src.FontSize
	}
	if src.FontColor != "" {
		dst.FontColor = src.FontColor
	}
	if src.Align != "" {
		dst.Align = src.Align
	}
	if src.LineHeight > 0 {
		dst.LineHeight = src.LineHeight
		dst.LineHeightPt = 0
	}
	if src.LineHeightPt > 0 {
		dst.LineHeightPt = src.LineHeightPt
	}
	if src.TextDecoration != "" {
		dst.TextDecoration = src.TextDecoration
	}
	if src.TextTransform != "" {
		dst.TextTransform = src.TextTransform
	}
	if src.LetterSpacingSet {
		dst.LetterSpacing = src.LetterSpacing
		dst.LetterSpacingSet = true
	}
}

func mergeTextBoxStyle(dst, src *PDFTextStyle) {
	if src.BackgroundColor != "" {
		dst.BackgroundColor = src.BackgroundColor
	}
	if src.BorderColor != "" {
		dst.BorderColor = src.BorderColor
	}
	if src.BorderStyle != "" {
		dst.BorderStyle = src.BorderStyle
	}
	if src.BorderWidth > 0 {
		dst.BorderWidth = src.BorderWidth
	}
	if src.BorderRadius > 0 {
		dst.BorderRadius = src.BorderRadius
	}
	if src.PaddingTop > 0 {
		dst.PaddingTop = src.PaddingTop
	}
	if src.PaddingRight > 0 {
		dst.PaddingRight = src.PaddingRight
	}
	if src.PaddingBottom > 0 {
		dst.PaddingBottom = src.PaddingBottom
	}
	if src.PaddingLeft > 0 {
		dst.PaddingLeft = src.PaddingLeft
	}
}

func (base PDFTextStyle) withDefaults() PDFTextStyle {
	if base.FontFace == "" {
		base.FontFace = "Helvetica"
	}
	if base.FontSize <= 0 {
		base.FontSize = 10
	}
	if base.FontColor == "" {
		base.FontColor = "#000"
	}
	if base.Align == "" {
		base.Align = TextAlignLeft
	}
	if base.LineHeight <= 0 {
		base.LineHeight = defaultLineHeight
	}
	return base
}

// PDFTextBox defines the desired bounding box and fit strategy.
type PDFTextBox struct {
	X      float64
	Y      float64
	Width  float64
	Height float64
	Fit    TextFitMode
}

// StyleVariant holds the font rendering attributes for a single named style
// variant (Normal, Small, Title, etc.).  It is defined here so that pdflayout
// can use it without importing the invoice package.
type StyleVariant struct {
	FontFace  string
	FontColor string
	FontSize  int
}
