package svgpdf

import (
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

const svgMarkupWrapStageCount = 3

type svgMarkupWrapReader struct {
	prefix string
	body   string
	suffix string
	stage  int
	offset int
}

func (r *svgMarkupWrapReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	total := 0
	for total < len(p) && r.stage < svgMarkupWrapStageCount {
		cur := r.part(r.stage)
		if r.offset >= len(cur) {
			r.stage++
			r.offset = 0
			continue
		}
		n := copy(p[total:], cur[r.offset:])
		r.offset += n
		total += n
	}
	if total == 0 {
		return 0, io.EOF
	}
	return total, nil
}

func (r *svgMarkupWrapReader) part(stage int) string {
	switch stage {
	case 0:
		return r.prefix
	case 1:
		return r.body
	default:
		return r.suffix
	}
}

// ParseString parses raw SVG markup (or an HTML snippet containing an <svg>)
// into a Document.
func ParseString(raw string, limits Limits) (*Document, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, errors.New("svg markup is empty")
	}
	parsed, err := html.Parse(&svgMarkupWrapReader{prefix: "<html><body>", body: raw, suffix: "</body></html>"})
	if err != nil {
		return nil, fmt.Errorf("parse svg html: %w", err)
	}
	svgNode := findFirstElement(parsed, "svg")
	if svgNode == nil {
		return nil, errors.New("no <svg> element found")
	}
	return ParseHTMLNode(svgNode, limits)
}

// ParseHTMLNode converts an *html.Node representing an <svg> element into a
// Document, indexing <defs>, gradients, and clip paths while enforcing limits.
func ParseHTMLNode(svgNode *html.Node, limits Limits) (*Document, error) {
	if svgNode == nil || svgNode.Type != html.ElementNode || !strings.EqualFold(svgNode.Data, "svg") {
		return nil, errors.New("root node must be an <svg> element")
	}
	lim := limits.withDefaults()
	doc := &Document{
		DefsByID:  make(map[string]*Node),
		Gradients: make(map[string]*Gradient),
		ClipPaths: make(map[string]*ClipPath),
		Patterns:  make(map[string]*Pattern),
		Markers:   make(map[string]*Marker),
		Masks:     make(map[string]*Mask),
	}
	nodeMap := make(map[*html.Node]*Node)
	counter := 0
	root, err := convertHTMLNode(svgNode, doc, nodeMap, lim, &counter, 1)
	if err != nil {
		return nil, err
	}
	if err := applyEmbeddedStylesheets(svgNode, nodeMap, lim.MaxStyleBytes); err != nil {
		return nil, err
	}
	indexDefinitionsTree(doc, root)
	doc.Root = root
	populateRootMetrics(doc, root)
	return doc, nil
}

func findFirstElement(n *html.Node, tag string) *html.Node {
	if n == nil {
		return nil
	}
	if n.Type == html.ElementNode && strings.EqualFold(n.Data, tag) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findFirstElement(c, tag); found != nil {
			return found
		}
	}
	return nil
}

func convertHTMLNode(n *html.Node, doc *Document, nodeMap map[*html.Node]*Node, lim Limits, count *int, depth int) (*Node, error) {
	if depth > lim.MaxDepth {
		return nil, fmt.Errorf("svg depth limit exceeded: limit=%d", lim.MaxDepth)
	}
	*count++
	if *count > lim.MaxNodes {
		return nil, fmt.Errorf("svg node limit exceeded: limit=%d", lim.MaxNodes)
	}

	node := &Node{
		Tag:   strings.ToLower(strings.TrimSpace(n.Data)),
		Attrs: make(map[string]string, len(n.Attr)),
	}
	nodeMap[n] = node
	for _, a := range n.Attr {
		key := normaliseSVGAttrKey(a.Namespace, a.Key)
		node.Attrs[key] = a.Val
	}
	if rawStyle, ok := node.Attrs["style"]; ok {
		node.StyleMap, node.ImportantMap = parseInlineStyle(rawStyle)
	}
	if id := strings.TrimSpace(node.Attrs["id"]); id != "" {
		node.ID = id
		doc.DefsByID[id] = node
	}

	var textBuf strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if err := appendConvertedChild(node, c, &textBuf, doc, nodeMap, lim, count, depth); err != nil {
			return nil, err
		}
	}
	node.Text = textBuf.String()
	return node, nil
}

const (
	svgTagTextRun  = "#text"
	svgTagTspan    = "tspan"
	svgTagTextPath = "textpath"
)

func appendConvertedChild(parent *Node, child *html.Node, textBuf *strings.Builder, doc *Document, nodeMap map[*html.Node]*Node, lim Limits, count *int, depth int) error {
	switch child.Type {
	case html.TextNode:
		switch parent.Tag {
		case "text", svgTagTspan, svgTagTextPath:
			if len(parent.Children) > 0 {
				parent.Children = append(parent.Children, &Node{Tag: svgTagTextRun, Text: child.Data})
			} else {
				textBuf.WriteString(child.Data)
			}
		}
		return nil
	case html.ElementNode:
		if (parent.Tag == "text" || parent.Tag == svgTagTspan || parent.Tag == svgTagTextPath) && textBuf.Len() > 0 {
			parent.Children = append(parent.Children, &Node{Tag: svgTagTextRun, Text: textBuf.String()})
			textBuf.Reset()
		}
		converted, err := convertHTMLNode(child, doc, nodeMap, lim, count, depth+1)
		if err != nil {
			return err
		}
		parent.Children = append(parent.Children, converted)
		return nil
	case html.ErrorNode, html.DocumentNode, html.CommentNode, html.DoctypeNode, html.RawNode:
		return nil
	default:
		return nil
	}
}

func stripImportantCSSValue(raw string) (string, bool) {
	const importantSuffix = "!important"
	val := strings.TrimSpace(raw)
	if len(val) >= len(importantSuffix) && strings.EqualFold(val[len(val)-len(importantSuffix):], importantSuffix) {
		return strings.TrimSpace(val[:len(val)-len(importantSuffix)]), true
	}
	return val, false
}

func normaliseSVGAttrKey(ns, key string) string {
	lower := strings.ToLower(strings.TrimSpace(key))
	if ns != "" && lower == "href" {
		return "xlink:href"
	}
	return lower
}

func parseInlineStyle(raw string) (map[string]string, map[string]string) {
	out := make(map[string]string)
	var important map[string]string
	for decl := range strings.SplitSeq(raw, ";") {
		rawKey, rawVal, ok := strings.Cut(decl, ":")
		if !ok {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(rawKey))
		v, isImp := stripImportantCSSValue(rawVal)
		if k == "" || v == "" {
			continue
		}
		if isImp {
			if important == nil {
				important = make(map[string]string)
			}
			important[k] = v
		} else {
			out[k] = v
		}
	}
	return out, important
}

func populateRootMetrics(doc *Document, root *Node) {
	doc.ViewBox = parseViewBox(root.Attrs["viewbox"])
	doc.AspectRatio = parsePreserveAspectRatio(root.Attrs["preserveaspectratio"])
	refW, refH := 0.0, 0.0
	if doc.ViewBox.Valid {
		refW, refH = doc.ViewBox.Width, doc.ViewBox.Height
	}
	if rawW := root.prop("width"); rawW != "" && !strings.HasSuffix(strings.TrimSpace(rawW), "%") {
		if w, ok := parseLength(rawW, refW); ok && w > 0 {
			doc.Width = w
			doc.HasWidth = true
		}
	}
	if rawH := root.prop("height"); rawH != "" && !strings.HasSuffix(strings.TrimSpace(rawH), "%") {
		if h, ok := parseLength(rawH, refH); ok && h > 0 {
			doc.Height = h
			doc.HasHeight = true
		}
	}
}

func indexDefinitionsTree(doc *Document, node *Node) {
	if node == nil {
		return
	}
	indexDefinitionNode(doc, node)
	for _, c := range node.Children {
		indexDefinitionsTree(doc, c)
	}
}

func indexDefinitionNode(doc *Document, node *Node) {
	if node.ID == "" {
		return
	}
	switch node.Tag {
	case "lineargradient":
		doc.Gradients[node.ID] = parseGradientNode(node, GradientLinear)
	case "radialgradient":
		doc.Gradients[node.ID] = parseGradientNode(node, GradientRadial)
	case "clippath":
		units := strings.TrimSpace(node.Attrs["clippathunits"])
		if units == "" {
			units = unitsUserSpaceOnUse
		}
		doc.ClipPaths[node.ID] = &ClipPath{
			ID:       node.ID,
			Units:    units,
			Children: node.Children,
		}
	case "pattern":
		doc.Patterns[node.ID] = parsePatternNode(node)
	case "marker":
		doc.Markers[node.ID] = parseMarkerNode(node)
	case "mask":
		doc.Masks[node.ID] = parseMaskNode(node)
	}
}

func parseGradientNode(node *Node, kind GradientKind) *Gradient {
	g := &Gradient{
		ID:    node.ID,
		Kind:  kind,
		Href:  fragmentID(node.href()),
		Units: strings.TrimSpace(node.Attrs["gradientunits"]),
	}
	if rawT := node.Attrs["gradienttransform"]; rawT != "" {
		if m, ok := ParseTransform(rawT); ok {
			g.Transform = m
			g.HasTransform = true
		}
	}
	parseGradientCoords(node, g)
	for _, c := range node.Children {
		if c.Tag == "stop" {
			g.Stops = append(g.Stops, parseGradientStop(c))
		}
	}
	return g
}

func parseGradientCoords(node *Node, g *Gradient) {
	if g.Kind == GradientLinear {
		g.X1, g.HasX1 = parseGradientCoord(node.Attrs["x1"])
		g.Y1, g.HasY1 = parseGradientCoord(node.Attrs["y1"])
		g.X2, g.HasX2 = parseGradientCoord(node.Attrs["x2"])
		g.Y2, g.HasY2 = parseGradientCoord(node.Attrs["y2"])
		return
	}
	g.CX, g.HasCX = parseGradientCoord(node.Attrs["cx"])
	g.CY, g.HasCY = parseGradientCoord(node.Attrs["cy"])
	g.R, g.HasR = parseGradientCoord(node.Attrs["r"])
	g.FX, g.HasFX = parseGradientCoord(node.Attrs["fx"])
	g.FY, g.HasFY = parseGradientCoord(node.Attrs["fy"])
}

func parseGradientCoord(raw string) (float64, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false
	}
	if strings.HasSuffix(trimmed, "%") {
		v, err := strconv.ParseFloat(strings.TrimSpace(trimmed[:len(trimmed)-1]), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
		return v / percentDivisor, true
	}
	v, err := strconv.ParseFloat(trimmed, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func parseGradientStop(node *Node) GradientStop {
	offset, ok := parseGradientCoord(node.Attrs["offset"])
	if !ok {
		offset = 0
	}
	stop := GradientStop{
		Offset:  clampUnit(offset),
		Color:   Color{R: 0, G: 0, B: 0, A: 1},
		Opacity: 1.0,
	}
	if rawColor := node.prop("stop-color"); rawColor != "" {
		if strings.EqualFold(rawColor, "currentcolor") {
			stop.CurrentColor = true
		} else if c, ok := ParseColor(rawColor); ok {
			stop.Color = c
		}
	}
	if rawOpacity := node.prop("stop-opacity"); rawOpacity != "" {
		if a, ok := parseAlphaValue(rawOpacity); ok {
			stop.Opacity = a
		}
	}
	return stop
}

func (n *Node) prop(name string) string {
	if n == nil {
		return ""
	}
	if v, ok := n.ImportantMap[name]; ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	if v, ok := n.StyleMap[name]; ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	if v, ok := n.CSSMap[name]; ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return strings.TrimSpace(n.Attrs[name])
}

func (n *Node) href() string {
	if v := strings.TrimSpace(n.Attrs["href"]); v != "" {
		return v
	}
	return strings.TrimSpace(n.Attrs["xlink:href"])
}

func fragmentID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "#") && len(trimmed) > 1 {
		return trimmed[1:]
	}
	return ""
}
