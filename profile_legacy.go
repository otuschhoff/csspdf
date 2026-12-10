package csspdf

import (
	"github.com/otuschhoff/csspdf/internal/pdfrender"
	"github.com/otuschhoff/gofpdf"
)

func legacyProfileTemplateFactories() map[string]pdfrender.TemplateFactory {
	ringLogo := func(pdf *gofpdf.Fpdf) gofpdf.Template {
		return pdfrender.CreateRingLogoTemplate(pdf, pdfrender.LogoBaseRadius, pdfrender.LogoTplCenter, pdfrender.LogoTplCenter)
	}
	noticeIcon := func(pdf *gofpdf.Fpdf) gofpdf.Template {
		return pdfrender.CreateNoticeIconTemplate(pdf)
	}
	return map[string]pdfrender.TemplateFactory{
		"ringlogo":    ringLogo,
		"ring-logo":   ringLogo,
		"ring_logo":   ringLogo,
		"noticeicon":  noticeIcon,
		"notice-icon": noticeIcon,
		"notice_icon": noticeIcon,
	}
}
