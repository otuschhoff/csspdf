package csspdf

import (
	"github.com/otuschhoff/gofpdf"

	"github.com/otuschhoff/csspdf/internal/pdfrender"
)

func createLegacyRingLogoTemplate(pdf *gofpdf.Fpdf) gofpdf.Template {
	return pdfrender.CreateRingLogoTemplate(pdf, pdfrender.LogoBaseRadius, pdfrender.LogoTplCenter, pdfrender.LogoTplCenter)
}

//nolint:gochecknoglobals // read-only built-in template factory registry shared across renders
var staticLegacyTemplateFactories = map[string]pdfrender.TemplateFactory{
	"ringlogo":    createLegacyRingLogoTemplate,
	"ring-logo":   createLegacyRingLogoTemplate,
	"ring_logo":   createLegacyRingLogoTemplate,
	"noticeicon":  pdfrender.CreateNoticeIconTemplate,
	"notice-icon": pdfrender.CreateNoticeIconTemplate,
	"notice_icon": pdfrender.CreateNoticeIconTemplate,
}

func legacyProfileTemplateFactories() map[string]pdfrender.TemplateFactory {
	return staticLegacyTemplateFactories
}
