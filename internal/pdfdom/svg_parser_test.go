package pdfdom

import (
	"strings"
	"testing"
)

func TestParseHTMLDocFlowWithInlineSVG(t *testing.T) {
	t.Parallel()

	htmlFrag := `
<svg class="hero" viewBox="0 0 100 50"><rect width="100" height="50" fill="#2563eb"/></svg>
<div>
  <span>Before</span>
  <svg viewBox="0 0 20 20"><circle cx="10" cy="10" r="8" fill="#16a34a"/></svg>
</div>
<p>Inline <svg viewBox="0 0 12 12"><line x1="0" y1="0" x2="12" y2="12" stroke="#000"/></svg></p>
<table>
  <tbody>
    <tr>
      <td><svg viewBox="0 0 16 16"><rect width="16" height="16" fill="#f59e0b"/></svg></td>
    </tr>
  </tbody>
</table>
<create-template name="badge" width="30" height="30">
  <svg viewBox="0 0 30 30"><circle cx="15" cy="15" r="12" fill="#dc2626"/></svg>
</create-template>
`
	cssText := `svg.hero { width: 120pt; margin-top: 8pt; }`

	elements, err := ParseHTMLDocFlow(htmlFrag, cssText)
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow failed: %v", err)
	}
	if len(elements) != 5 {
		t.Fatalf("expected 5 root elements, got %d", len(elements))
	}

	hero, ok := elements[0].(*ElemSVG)
	if !ok {
		t.Fatalf("expected elements[0] to be *ElemSvg, got %T", elements[0])
	}
	if hero.ElementType() != "svg" {
		t.Fatalf("ElementType() = %q, want svg", hero.ElementType())
	}
	if w, _ := hero.Attribute("width"); w != "120pt" {
		t.Fatalf("expected CSS width 120pt, got %q", w)
	}
	if !strings.Contains(hero.RawMarkup, "viewBox=\"0 0 100 50\"") {
		t.Fatalf("expected viewBox in RawMarkup, got %q", hero.RawMarkup)
	}
	if err := hero.Add(NewElemBr()); err == nil {
		t.Fatal("expected ElemSvg.Add to reject children")
	}

	div, ok := elements[1].(*ElemDiv)
	if !ok || len(div.ElementChildren()) < 2 {
		t.Fatalf("expected div with svg child, got %T (%d children)", elements[1], len(div.ElementChildren()))
	}
	if _, isSvg := div.ElementChildren()[1].(*ElemSVG); !isSvg {
		t.Fatalf("expected second div child to be *ElemSvg, got %T", div.ElementChildren()[1])
	}

	pDiv, ok := elements[2].(*ElemDiv)
	if !ok || len(pDiv.ElementChildren()) < 2 {
		t.Fatalf("expected paragraph div with svg child, got %T", elements[2])
	}
	if _, isSvg := pDiv.ElementChildren()[1].(*ElemSVG); !isSvg {
		t.Fatalf("expected second paragraph child to be *ElemSvg, got %T", pDiv.ElementChildren()[1])
	}

	table, ok := elements[3].(*ElemTable)
	if !ok {
		t.Fatalf("expected table, got %T", elements[3])
	}
	tbody := table.ElementChildren()[0].(*ElemTbody)
	tr := tbody.ElementChildren()[0].(*ElemTr)
	td := tr.ElementChildren()[0].(*ElemTd)
	if _, isSvg := td.ElementChildren()[0].(*ElemSVG); !isSvg {
		t.Fatalf("expected table cell child to be *ElemSvg, got %T", td.ElementChildren()[0])
	}

	tpl, ok := elements[4].(*ElemCreateTemplate)
	if !ok {
		t.Fatalf("expected create-template, got %T", elements[4])
	}
	if _, isSvg := tpl.ElementChildren()[0].(*ElemSVG); !isSvg {
		t.Fatalf("expected create-template child to be *ElemSvg, got %T", tpl.ElementChildren()[0])
	}
}
