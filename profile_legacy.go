package csspdf

import (
	"github.com/otuschhoff/gofpdf"

	"github.com/otuschhoff/csspdf/internal/pdfrender"
)

func legacyProfileTemplateFactories() map[string]pdfrender.TemplateFactory {
	ringLogo := func(pdf *gofpdf.Fpdf) gofpdf.Template {
		return pdfrender.CreateRingLogoTemplate(pdf, pdfrender.LogoBaseRadius, pdfrender.LogoTplCenter, pdfrender.LogoTplCenter)
	}
	noticeIcon := pdfrender.CreateNoticeIconTemplate
	return map[string]pdfrender.TemplateFactory{
		"ringlogo":    ringLogo,
		"ring-logo":   ringLogo,
		"ring_logo":   ringLogo,
		"noticeicon":  noticeIcon,
		"notice-icon": noticeIcon,
		"notice_icon": noticeIcon,
	}
}
