package pdfrender

import "github.com/otuschhoff/gofpdf"

const (
	// NoticeIconSize is the native vector coordinate extent (in pt) for the
	// built-in NoticeIcon template.
	NoticeIconSize = 32.0
)

// CreateNoticeIconTemplate builds a pure-vector circular notice ("!") badge as
// a PDF Form XObject with no background rectangle, so it composites cleanly
// over any surface while staying PDF/A-3b compliant.
func CreateNoticeIconTemplate(pdf *gofpdf.Fpdf) gofpdf.Template {
	return pdf.CreateTemplateCustomNamed(
		gofpdf.PointType{X: 0, Y: 0},
		gofpdf.SizeType{Wd: NoticeIconSize, Ht: NoticeIconSize},
		"NoticeIcon",
		func(t *gofpdf.Tpl) {
			drawNoticeIcon(t, NoticeIconSize)
		},
	)
}

func drawNoticeIcon(t *gofpdf.Tpl, size float64) {
	cx := size / 2
	cy := size / 2
	radius := size * 0.46875 // 15pt in a 32pt box, leaving room for stroke

	// Filled amber circle with subtle darker amber border; nothing is painted
	// outside the circle so the surrounding area remains transparent.
	t.SetFillColor(0xD9, 0xA3, 0x26)
	t.SetDrawColor(0xB8, 0x84, 0x14)
	t.SetLineWidth(size / 32.0)
	t.Circle(cx, cy, radius, "FD")

	// Crisp white exclamation mark: rounded vertical bar + dot.
	t.SetFillColor(0xFF, 0xFF, 0xFF)
	barHalfW := size * 0.065625 // 2.1pt
	barTop := size * 0.29       // cap center top
	barBot := size * 0.52       // cap center bottom
	t.Circle(cx, barTop, barHalfW, "F")
	t.Rect(cx-barHalfW, barTop, 2*barHalfW, barBot-barTop, "F")
	t.Circle(cx, barBot, barHalfW, "F")

	dotY := size * 0.725
	dotR := size * 0.06875 // 2.2pt
	t.Circle(cx, dotY, dotR, "F")
}
