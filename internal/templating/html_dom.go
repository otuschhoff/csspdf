package templating

import (
	"strings"

	"golang.org/x/net/html"
)

// CaptureAttrNames snapshots the set of inline attribute keys present on every
// element under root before CSS rules are applied.
func CaptureAttrNames(root *html.Node) map[*html.Node]map[string]struct{} {
	attrs := make(map[*html.Node]map[string]struct{})
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n == nil {
			return
		}
		if n.Type == html.ElementNode && len(n.Attr) > 0 {
			names := make(map[string]struct{}, len(n.Attr))
			for _, attr := range n.Attr {
				names[attr.Key] = struct{}{}
			}
			attrs[n] = names
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return attrs
}

// SetOrReplaceAttr sets key=value on node, replacing any existing entry.
func SetOrReplaceAttr(node *html.Node, key, value string) {
	if node == nil {
		return
	}
	for idx := range node.Attr {
		if node.Attr[idx].Key == key {
			node.Attr[idx].Val = value
			return
		}
	}
	node.Attr = append(node.Attr, html.Attribute{Key: key, Val: value})
}

// FindFirst returns the first element descendant matching tag in tree order.
func FindFirst(n *html.Node, tag string) *html.Node {
	if n == nil {
		return nil
	}
	if n.Type == html.ElementNode && n.Data == tag {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := FindFirst(c, tag); found != nil {
			return found
		}
	}
	return nil
}

// FindFirstByID returns the first element matching tag and id in tree order.
func FindFirstByID(n *html.Node, tag, id string) *html.Node {
	if n == nil {
		return nil
	}
	if n.Type == html.ElementNode && n.Data == tag && AttrVal(n, "id") == id {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := FindFirstByID(c, tag, id); found != nil {
			return found
		}
	}
	return nil
}

// AttrVal returns the attribute value for key on n, or "" when absent.
func AttrVal(n *html.Node, key string) string {
	if n == nil {
		return ""
	}
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// ElemChildren returns the direct element children of n.
func ElemChildren(n *html.Node) []*html.Node {
	if n == nil {
		return nil
	}
	var out []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			out = append(out, c)
		}
	}
	return out
}

// CollectText concatenates and trims direct text children of n.
func CollectText(n *html.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
	}
	return strings.TrimSpace(b.String())
}

// CollectDeepText recursively concatenates and normalizes all descendant text
// nodes under n in document order.
func CollectDeepText(n *html.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			switch c.Type {
			case html.TextNode:
				b.WriteString(c.Data)
			case html.ElementNode:
				walk(c)
			case html.ErrorNode, html.DocumentNode, html.CommentNode, html.DoctypeNode, html.RawNode:
			}
		}
	}
	walk(n)
	return strings.TrimSpace(NormaliseInlineTextNode(b.String()))
}

// NormaliseInlineTextNode collapses internal runs of HTML whitespace while
// preserving a single boundary space when raw begins or ends with whitespace.
func NormaliseInlineTextNode(raw string) string {
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw))
	hasNonSpace := false
	inSpace := false
	for i := range len(raw) {
		ch := raw[i]
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\f' {
			inSpace = true
			continue
		}
		if inSpace {
			b.WriteByte(' ')
			inSpace = false
		}
		b.WriteByte(ch)
		hasNonSpace = true
	}
	if !hasNonSpace {
		return ""
	}
	if inSpace {
		b.WriteByte(' ')
	}
	return b.String()
}
