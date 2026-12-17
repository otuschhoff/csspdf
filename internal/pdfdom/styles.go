package pdfdom

// TextAlign controls horizontal text alignment inside a bounding box.
type TextAlign string

const (
	TextAlignLeft   TextAlign = "left"
	TextAlignCenter TextAlign = "center"
	TextAlignRight  TextAlign = "right"
)

// TextFitMode controls how text behaves inside a constrained width/height.
type TextFitMode string

const (
	TextFitWrap TextFitMode = "wrap"
	TextFitClip TextFitMode = "clip"
)

// PDFTextStyle defines text styling and supports inheritance.
type PDFTextStyle struct {
	FontFace        string
	FontStyle       string
	FontStyleSet    bool
	FontSize        float64
	FontColor       string
	Align           TextAlign
	LineHeight      float64
	BackgroundColor string
	BorderColor     string
	BorderStyle     string
	BorderWidth     float64
	BorderRadius    float64
	PaddingTop      float64
	PaddingRight    float64
	PaddingBottom   float64
	PaddingLeft     float64
}

// Merge returns a style where missing values from override are inherited from base.
func (base PDFTextStyle) Merge(override *PDFTextStyle) PDFTextStyle {
	res := base
	if override == nil {
		return res.withDefaults()
	}
	if override.FontFace != "" {
		res.FontFace = override.FontFace
	}
	if override.FontStyleSet {
		res.FontStyle = override.FontStyle
	}
	if override.FontSize > 0 {
		res.FontSize = override.FontSize
	}
	if override.FontColor != "" {
		res.FontColor = override.FontColor
	}
	if override.Align != "" {
		res.Align = override.Align
	}
	if override.LineHeight > 0 {
		res.LineHeight = override.LineHeight
	}
	if override.BackgroundColor != "" {
		res.BackgroundColor = override.BackgroundColor
	}
	if override.BorderColor != "" {
		res.BorderColor = override.BorderColor
	}
	if override.BorderStyle != "" {
		res.BorderStyle = override.BorderStyle
	}
	if override.BorderWidth > 0 {
		res.BorderWidth = override.BorderWidth
	}
	if override.BorderRadius > 0 {
		res.BorderRadius = override.BorderRadius
	}
	if override.PaddingTop > 0 {
		res.PaddingTop = override.PaddingTop
	}
	if override.PaddingRight > 0 {
		res.PaddingRight = override.PaddingRight
	}
	if override.PaddingBottom > 0 {
		res.PaddingBottom = override.PaddingBottom
	}
	if override.PaddingLeft > 0 {
		res.PaddingLeft = override.PaddingLeft
	}
	return res.withDefaults()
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
		base.LineHeight = 1.2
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
