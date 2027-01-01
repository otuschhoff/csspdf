package csspdf

import (
	"io"
	"log/slog"
	"time"
)

// PageMargins defines default page margins in PDF points.
type PageMargins struct {
	Top    float64
	Right  float64
	Bottom float64
	Left   float64
}

// Section describes one rendered flow section and its payload transformer.
type Section struct {
	Template    string        `json:"template"`
	Transformer string        `json:"transformer"`
	Payload     PayloadConfig `json:"payload"`
}

// PayloadConfig configures how a section's template payload is assembled.
type PayloadConfig struct {
	IncludeSource bool              `json:"includeSource"`
	Runtime       map[string]string `json:"runtime"`
	I18nVars      map[string]string `json:"i18nVars"`
	Static        map[string]any    `json:"static"`
	LocalePath    string            `json:"localePath"`
}

// Flow defines the ordered main-flow sections and page-number overlay section.
type Flow struct {
	MainFlow   []Section `json:"mainFlow"`
	PageNumber Section   `json:"pageNumber"`
}

// CSSLayer is a resolved stylesheet layer.
// Layers are applied in order and then legacy Assets.CSS is applied last.
type CSSLayer struct {
	Name     string
	CSS      string
	Optional bool
}

// HTMLLayer is a resolved template layer.
// Layers are parsed in order and then legacy Assets.HTML is parsed last,
// allowing legacy HTML to override shared block defaults.
type HTMLLayer struct {
	Name     string
	HTML     string
	Optional bool
}

// Assets holds resolved HTML templates, CSS stylesheets, flow config, and
// source data ready for rendering.
type Assets struct {
	HTML       string
	HTMLLayers []HTMLLayer
	CSS        string
	CSSLayers  []CSSLayer
	Flow       Flow
	SourceData map[string]any
}

// RenderInput contains all data and options needed to render a flow-driven PDF.
type RenderInput struct {
	OutputPath string
	// AssetBaseDir is the profile directory. Automatic font discovery checks
	// fonts below this directory, then its parent and grandparent, in that order.
	AssetBaseDir             string
	EnableI18nTemplateMacros bool
	Assets                   Assets
	AssetInput               *AssetInput
	SourceData               any
	I18nSource               JSONSource
	FontRegistrations        []FontRegistration
	PageWidth                float64
	PageHeight               float64
	PageFormat               string
	PageOrientation          string
	DefaultLocale            string
	DefaultCurrencyCode      string
	DefaultMargins           PageMargins
	// Now supplies template time and, when non-nil, fixes PDF creation and
	// modification metadata for byte-reproducible rendering.
	Now              func() time.Time
	FuncMapFactoryEx FuncMapFactoryWithContext
	FuncMapFactory   FuncMapFactory
	// SlogLogger receives structured slog warnings during rendering. When set,
	// it takes precedence over Logger and WarningWriter.
	SlogLogger       *slog.Logger
	Logger           Logger
	ResourceResolver ResourceResolver
	Limits           RenderLimits
	// AllowPartialRender preserves the legacy behavior of logging recoverable
	// template and element errors while emitting a potentially incomplete PDF.
	//
	// Deprecated: use strict rendering, the default. Scheduled for removal in
	// v0.3.0.
	AllowPartialRender bool
	// Deprecated: use Logger. Scheduled for removal in v0.3.0.
	WarningWriter io.Writer
}

// FontRegistration declares one font family/style with ordered candidate file
// paths. The first existing path will be registered.
type FontRegistration struct {
	Family  string
	Style   string
	Sources []string
}
