package pdfrender

import "github.com/otuschhoff/gofpdf"

const (
	// NoticeIconSize is the native vector coordinate extent (in pt) for the
	// built-in NoticeIcon template.
	NoticeIconSize = 32.0

	noticeRadiusRatio    = 0.46875 // 15pt in a 32pt box, leaving room for stroke
	noticeBarHalfWRatio  = 0.065625
	noticeBarTopRatio    = 0.29
	noticeBarBottomRatio = 0.52
	noticeDotYRatio      = 0.725
	noticeDotRadiusRatio = 0.06875

	noticeFillR, noticeFillG, noticeFillB       = 0xD9, 0xA3, 0x26
	noticeStrokeR, noticeStrokeG, noticeStrokeB = 0xB8, 0x84, 0x14
	noticeWhite                                 = 0xFF
)

// CreateNoticeIconTemplate builds a pure-vector circular notice ("!") badge as
// a PDF Form XObject with no background rectangle, so it composites cleanly
// over any surface while staying PDF/A-3b compliant.
func CreateNoticeIconTemplate(pdf *gofpdf.Fpdf) gofpdf.Template {
	if pdf == nil {
		return nil
	}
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
	radius := size * noticeRadiusRatio

	// Filled amber circle with subtle darker amber border; nothing is painted
	// outside the circle so the surrounding area remains transparent.
	t.SetFillColor(noticeFillR, noticeFillG, noticeFillB)
	t.SetDrawColor(noticeStrokeR, noticeStrokeG, noticeStrokeB)
	t.SetLineWidth(size / NoticeIconSize)
	t.Circle(cx, cy, radius, "FD")

	// Crisp white exclamation mark: rounded vertical bar + dot.
	t.SetFillColor(noticeWhite, noticeWhite, noticeWhite)
	barHalfW := size * noticeBarHalfWRatio
	barTop := size * noticeBarTopRatio
	barBot := size * noticeBarBottomRatio
	t.Circle(cx, barTop, barHalfW, "F")
	t.Rect(cx-barHalfW, barTop, 2*barHalfW, barBot-barTop, "F")
	t.Circle(cx, barBot, barHalfW, "F")

	dotY := size * noticeDotYRatio
	dotR := size * noticeDotRadiusRatio
	t.Circle(cx, dotY, dotR, "F")
}
