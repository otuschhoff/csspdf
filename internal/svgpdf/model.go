// Package svgpdf parses a practical subset of SVG and renders it natively as
// PDF vector graphics via gofpdf Form XObjects.
package svgpdf

const (
	defaultSVGWidth        = 300.0
	defaultSVGHeight       = 150.0
	defaultFontSizePt      = 12.0
	opaqueAlphaThreshold   = 0.999
	degreesPerHalfTurn     = 180.0
	percentDivisor         = 100.0
	blendModeNormal        = "Normal"
	fillRuleEvenOdd        = "evenodd"
	fillRuleNonZero        = "nonzero"
	unitsUserSpaceOnUse    = "userSpaceOnUse"
	unitsObjectBoundingBox = "objectBoundingBox"
	svgValueNone           = "none"
	svgTagUse              = "use"
	defaultAspectAlign     = "xMidYMid"
	aspectCenterFactor     = 0.5
	textAnchorStart        = "start"
	textAnchorMiddle       = "middle"
	textAnchorEnd          = "end"

	defaultMaxNodes         = 4096
	defaultMaxDepth         = 64
	defaultMaxPathCommands  = 16384
	defaultMaxUseExpansions = 256
	defaultMaxUseDepth      = 16
	defaultMaxPatternTiles  = 256
	defaultMaxImageBytes    = 4 << 20
	defaultMaxImagePixels   = 25_000_000
	defaultMaxStyleBytes    = 256 << 10
)

// Limits bounds SVG parsing and rendering to prevent resource exhaustion.
type Limits struct {
	MaxNodes         int
	MaxDepth         int
	MaxPathCommands  int
	MaxUseExpansions int
	MaxUseDepth      int
	MaxPatternTiles  int
	MaxImageBytes    int64
	MaxImagePixels   int64
	MaxStyleBytes    int64
}

// DefaultLimits returns conservative safety limits for untrusted SVG input.
func DefaultLimits() Limits {
	return Limits{
		MaxNodes:         defaultMaxNodes,
		MaxDepth:         defaultMaxDepth,
		MaxPathCommands:  defaultMaxPathCommands,
		MaxUseExpansions: defaultMaxUseExpansions,
		MaxUseDepth:      defaultMaxUseDepth,
		MaxPatternTiles:  defaultMaxPatternTiles,
		MaxImageBytes:    defaultMaxImageBytes,
		MaxImagePixels:   defaultMaxImagePixels,
		MaxStyleBytes:    defaultMaxStyleBytes,
	}
}

func (l Limits) withDefaults() Limits {
	def := DefaultLimits()
	if l.MaxNodes <= 0 {
		l.MaxNodes = def.MaxNodes
	}
	if l.MaxDepth <= 0 {
		l.MaxDepth = def.MaxDepth
	}
	if l.MaxPathCommands <= 0 {
		l.MaxPathCommands = def.MaxPathCommands
	}
	if l.MaxUseExpansions <= 0 {
		l.MaxUseExpansions = def.MaxUseExpansions
	}
	if l.MaxUseDepth <= 0 {
		l.MaxUseDepth = def.MaxUseDepth
	}
	if l.MaxPatternTiles <= 0 {
		l.MaxPatternTiles = def.MaxPatternTiles
	}
	if l.MaxImageBytes <= 0 {
		l.MaxImageBytes = def.MaxImageBytes
	}
	if l.MaxImagePixels <= 0 {
		l.MaxImagePixels = def.MaxImagePixels
	}
	if l.MaxStyleBytes <= 0 {
		l.MaxStyleBytes = def.MaxStyleBytes
	}
	return l
}

// ImageResource holds decoded image bytes and optional pre-validated pixel
// dimensions for an <image> inside an <svg>.
type ImageResource struct {
	Name   string
	Type   string // "PNG", "JPG", or "GIF"
	Data   []byte
	Width  int
	Height int
}

// ImageLoader resolves a relative/confined <image href="..."> inside an <svg>.
type ImageLoader func(href string) (ImageResource, error)

// FontSelection describes a resolved PDF font family and style for SVG text.
type FontSelection struct {
	Family string
	Style  string
}

// FontResolver maps an SVG font-family/weight/style request onto an available
// PDF font registered on the target gofpdf document.
type FontResolver func(family, weight, style string) (FontSelection, bool)

// Options configures SVG rendering into a PDF document.
type Options struct {
	Limits       Limits
	TemplateName string
	ResolveFont  FontResolver
	DefaultFont  FontSelection
	ImageLoader  ImageLoader
	Warnf        func(format string, args ...any)
}

// Color represents an sRGB color with an alpha channel in [0, 1].
type Color struct {
	R, G, B uint8
	A       float64
}

// PaintKind identifies how a fill or stroke is painted.
type PaintKind int

const (
	PaintUnset PaintKind = iota
	PaintNone
	PaintColor
	PaintCurrentColor
	PaintURL
)

// Paint represents an SVG fill or stroke value, including an optional SVG 1.1
// §11.2 fallback paint when Kind == PaintURL.
type Paint struct {
	Kind          PaintKind
	Color         Color
	RefID         string
	FallbackKind  PaintKind
	FallbackColor Color
}

// ViewBox represents an SVG viewBox="minX minY width height".
type ViewBox struct {
	MinX   float64
	MinY   float64
	Width  float64
	Height float64
	Valid  bool
}

// PreserveAspectRatio controls how a viewBox maps into a viewport.
type PreserveAspectRatio struct {
	Align string // "none", "xMidYMid", "xMinYMin", etc.
	Slice bool   // true for "slice", false for "meet"
}

// Rect represents an axis-aligned 2D bounding box in SVG user coordinates.
type Rect struct {
	MinX  float64
	MinY  float64
	MaxX  float64
	MaxY  float64
	Valid bool
}

func (r *Rect) width() float64  { return r.MaxX - r.MinX }
func (r *Rect) height() float64 { return r.MaxY - r.MinY }

func (r *Rect) includePoint(x, y float64) {
	if !r.Valid {
		r.MinX, r.MaxX = x, x
		r.MinY, r.MaxY = y, y
		r.Valid = true
		return
	}
	if x < r.MinX {
		r.MinX = x
	}
	if x > r.MaxX {
		r.MaxX = x
	}
	if y < r.MinY {
		r.MinY = y
	}
	if y > r.MaxY {
		r.MaxY = y
	}
}

// GradientKind distinguishes linear and radial gradients.
type GradientKind int

const (
	GradientLinear GradientKind = iota
	GradientRadial
)

// GradientStop is a single color stop inside an SVG gradient.
type GradientStop struct {
	Offset       float64
	Color        Color
	Opacity      float64
	CurrentColor bool
}

// Gradient stores a parsed <linearGradient> or <radialGradient>.
type Gradient struct {
	ID           string
	Kind         GradientKind
	Href         string
	Units        string // "objectBoundingBox" (default) or "userSpaceOnUse"
	HasTransform bool
	Transform    Matrix
	X1, Y1       float64
	X2, Y2       float64
	HasX1, HasY1 bool
	HasX2, HasY2 bool
	CX, CY, R    float64
	FX, FY       float64
	HasCX, HasCY bool
	HasR         bool
	HasFX, HasFY bool
	Stops        []GradientStop
}

// ClipPath stores a parsed <clipPath> definition.
type ClipPath struct {
	ID       string
	Units    string // "userSpaceOnUse" (default) or "objectBoundingBox"
	Children []*Node
}

// Pattern stores a parsed <pattern> definition.
type Pattern struct {
	ID            string
	Href          string
	Units         string // "objectBoundingBox" (default) or "userSpaceOnUse"
	ContentUnits  string // "userSpaceOnUse" (default) or "objectBoundingBox"
	HasTransform  bool
	Transform     Matrix
	X, Y          float64
	Width, Height float64
	HasX, HasY    bool
	HasWidth      bool
	HasHeight     bool
	ViewBox       ViewBox
	AspectRatio   PreserveAspectRatio
	Children      []*Node
}

// Marker stores a parsed <marker> definition.
type Marker struct {
	ID           string
	Units        string // "strokeWidth" (default) or "userSpaceOnUse"
	Orient       string // "auto", "auto-start-reverse", or angle
	RefX, RefY   float64
	MarkerWidth  float64
	MarkerHeight float64
	Disabled     bool
	ViewBox      ViewBox
	AspectRatio  PreserveAspectRatio
	Children     []*Node
}

// Mask stores a parsed <mask> definition.
type Mask struct {
	ID           string
	Units        string // "objectBoundingBox" (default) or "userSpaceOnUse"
	ContentUnits string // "userSpaceOnUse" (default) or "objectBoundingBox"
	X, Y         float64
	Width        float64
	Height       float64
	HasRect      bool
	Children     []*Node
}

// Node represents a single parsed SVG element in the document tree.
type Node struct {
	Tag          string
	ID           string
	Attrs        map[string]string
	CSSMap       map[string]string
	StyleMap     map[string]string
	ImportantMap map[string]string
	Text         string
	Children     []*Node
}

// Document represents a parsed SVG root element with indexed definitions.
type Document struct {
	Root        *Node
	Width       float64
	Height      float64
	HasWidth    bool
	HasHeight   bool
	ViewBox     ViewBox
	AspectRatio PreserveAspectRatio
	DefsByID    map[string]*Node
	Gradients   map[string]*Gradient
	ClipPaths   map[string]*ClipPath
	Patterns    map[string]*Pattern
	Markers     map[string]*Marker
	Masks       map[string]*Mask
}

// IntrinsicSize returns the document's natural width and height in PDF points.
// When explicit width/height are omitted, viewBox dimensions are used, falling
// back to the SVG standard 300x150 viewport when neither is present.
func (d *Document) IntrinsicSize() (float64, float64) {
	if d == nil {
		return 0, 0
	}
	hasW := d.HasWidth && d.Width > 0
	hasH := d.HasHeight && d.Height > 0
	hasVB := d.ViewBox.Valid && d.ViewBox.Width > 0 && d.ViewBox.Height > 0
	if hasW && hasH {
		return d.Width, d.Height
	}
	if hasVB {
		return intrinsicFromViewBox(d.ViewBox, d.Width, d.Height, hasW, hasH)
	}
	w, h := defaultSVGWidth, defaultSVGHeight
	if hasW {
		w = d.Width
	}
	if hasH {
		h = d.Height
	}
	return w, h
}

func intrinsicFromViewBox(vb ViewBox, w, h float64, hasW, hasH bool) (float64, float64) {
	if hasW {
		scaledH := w * (vb.Height / vb.Width)
		if isFiniteFloat(scaledH) && scaledH > 0 {
			return w, scaledH
		}
		return defaultSVGWidth, defaultSVGHeight
	}
	if hasH {
		scaledW := h * (vb.Width / vb.Height)
		if isFiniteFloat(scaledW) && scaledW > 0 {
			return scaledW, h
		}
		return defaultSVGWidth, defaultSVGHeight
	}
	return vb.Width, vb.Height
}
