package svgpdf

import (
	"math"
	"strconv"
	"strings"
)

const (
	pointsPerCSSPixel = 0.75 // 72pt / 96px per CSS Values & Units Level 3
	pointsPerInch     = 72.0
	cmPerInch         = 2.54
	mmPerInch         = 25.4
	qPerMm            = 4.0
	pointsPerPica     = 12.0
	exHeightFactor    = 0.5 // CSS Values & Units Level 3 §5.1.1 fallback when x-height metrics are unavailable
	remSuffixLen      = 3
)

// parseLength parses an SVG/CSS length into PDF points (1px = 0.75pt at 96dpi,
// unitless = 1 user unit) using defaultFontSizePt for font-relative em/ex units.
// Percentages resolve against ref when ref > 0.
func parseLength(raw string, ref float64) (float64, bool) {
	return parseLengthWithFont(raw, ref, defaultFontSizePt)
}

// parseLengthWithFont parses an SVG/CSS length into PDF points resolving
// font-relative em and ex units against fontSize (or defaultFontSizePt when
// fontSize <= 0) per W3C SVG 1.1 §7.10 and CSS Values & Units Level 3 §5.1.1.
func parseLengthWithFont(raw string, ref, fontSize float64) (float64, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false
	}
	lower := strings.ToLower(trimmed)
	if strings.HasSuffix(lower, "%") {
		v, err := strconv.ParseFloat(strings.TrimSpace(lower[:len(lower)-1]), 64)
		if err != nil || !isFiniteFloat(v) {
			return 0, false
		}
		result := v / percentDivisor
		if ref > 0 {
			result = v * ref / percentDivisor
		}
		if !isFiniteFloat(result) {
			return 0, false
		}
		return result, true
	}
	factor, numPart := splitLengthUnit(lower, fontSize)
	v, err := strconv.ParseFloat(strings.TrimSpace(numPart), 64)
	if err != nil || !isFiniteFloat(v) {
		return 0, false
	}
	result := v * factor
	if !isFiniteFloat(result) {
		return 0, false
	}
	return result, true
}

func splitLengthUnit(lower string, fontSize float64) (float64, string) {
	if fontSize <= 0 || !isFiniteFloat(fontSize) {
		fontSize = defaultFontSizePt
	}
	if strings.HasSuffix(lower, "rem") {
		return defaultFontSizePt, lower[:len(lower)-remSuffixLen]
	}
	if strings.HasSuffix(lower, "q") {
		return pointsPerInch / (mmPerInch * qPerMm), lower[:len(lower)-1]
	}
	if len(lower) < 2 {
		return 1.0, lower
	}
	switch lower[len(lower)-2:] {
	case "pt":
		return 1.0, lower[:len(lower)-2]
	case "px":
		return pointsPerCSSPixel, lower[:len(lower)-2]
	case "in":
		return pointsPerInch, lower[:len(lower)-2]
	case "cm":
		return pointsPerInch / cmPerInch, lower[:len(lower)-2]
	case "mm":
		return pointsPerInch / mmPerInch, lower[:len(lower)-2]
	case "pc":
		return pointsPerPica, lower[:len(lower)-2]
	case "em":
		return fontSize, lower[:len(lower)-2]
	case "ex":
		return fontSize * exHeightFactor, lower[:len(lower)-2]
	default:
		return 1.0, lower
	}
}

// parseUserCoord parses an SVG coordinate in user units (unitless values stay
// 1:1 in viewBox space; physical units convert to points; percentages resolve
// against ref) using defaultFontSizePt for em/ex units.
func parseUserCoord(raw string, ref float64) (float64, bool) {
	return parseUserCoordWithFont(raw, ref, defaultFontSizePt)
}

// parseUserCoordWithFont parses an SVG coordinate in user units while resolving
// font-relative em and ex units against fontSize per W3C SVG 1.1 §7.10.
func parseUserCoordWithFont(raw string, ref, fontSize float64) (float64, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false
	}
	lower := strings.ToLower(trimmed)
	if strings.HasSuffix(lower, "%") {
		v, err := strconv.ParseFloat(strings.TrimSpace(lower[:len(lower)-1]), 64)
		if err != nil || !isFiniteFloat(v) {
			return 0, false
		}
		result := v * ref / percentDivisor
		if !isFiniteFloat(result) {
			return 0, false
		}
		return result, true
	}
	if strings.HasSuffix(lower, "px") {
		v, err := strconv.ParseFloat(strings.TrimSpace(lower[:len(lower)-2]), 64)
		if err != nil || !isFiniteFloat(v) {
			return 0, false
		}
		return v, true
	}
	return parseLengthWithFont(trimmed, ref, fontSize)
}

const viewBoxValueCount = 4

func parseViewBox(raw string) ViewBox {
	var nums [viewBoxValueCount]float64
	count := 0
	i := 0
	for i < len(raw) {
		i = skipSeparators(raw, i)
		if i >= len(raw) {
			break
		}
		if count >= viewBoxValueCount {
			return ViewBox{}
		}
		num, next, ok := scanFloatToken(raw, i)
		if !ok || (next < len(raw) && !isSVGSeparator(raw[next])) {
			return ViewBox{}
		}
		nums[count] = num
		count++
		i = next
	}
	if count != viewBoxValueCount || nums[2] <= 0 || nums[3] <= 0 {
		return ViewBox{}
	}
	return ViewBox{
		MinX:   nums[0],
		MinY:   nums[1],
		Width:  nums[2],
		Height: nums[3],
		Valid:  true,
	}
}

func parsePreserveAspectRatio(raw string) PreserveAspectRatio {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return PreserveAspectRatio{Align: defaultAspectAlign}
	}
	idx := 0
	if strings.EqualFold(fields[0], "defer") {
		idx = 1
	}
	if idx >= len(fields) || len(fields) > idx+2 {
		return PreserveAspectRatio{Align: defaultAspectAlign}
	}
	align, ok := canonicalPreserveAspectAlign(fields[idx])
	if !ok {
		return PreserveAspectRatio{Align: defaultAspectAlign}
	}
	par := PreserveAspectRatio{Align: align}
	if idx+1 < len(fields) {
		switch strings.ToLower(fields[idx+1]) {
		case "meet":
		case "slice":
			if align != svgValueNone {
				par.Slice = true
			}
		default:
			return PreserveAspectRatio{Align: defaultAspectAlign}
		}
	}
	return par
}

func canonicalPreserveAspectAlign(token string) (string, bool) {
	switch strings.ToLower(token) {
	case svgValueNone:
		return svgValueNone, true
	case "xminymin":
		return "xMinYMin", true
	case "xmidymin":
		return "xMidYMin", true
	case "xmaxymin":
		return "xMaxYMin", true
	case "xminymid":
		return "xMinYMid", true
	case "xmidymid":
		return defaultAspectAlign, true
	case "xmaxymid":
		return "xMaxYMid", true
	case "xminymax":
		return "xMinYMax", true
	case "xmidymax":
		return "xMidYMax", true
	case "xmaxymax":
		return "xMaxYMax", true
	default:
		return "", false
	}
}

// computeViewBoxTransform computes the affine transform mapping viewBox coords
// into the target viewport [0, targetW] x [0, targetH].
func computeViewBoxTransform(vb ViewBox, par PreserveAspectRatio, targetW, targetH float64) Matrix {
	if !vb.Valid || vb.Width <= 0 || vb.Height <= 0 || targetW <= 0 || targetH <= 0 {
		return IdentityMatrix()
	}
	sx := targetW / vb.Width
	sy := targetH / vb.Height
	if !isFiniteFloat(sx) || !isFiniteFloat(sy) {
		return IdentityMatrix()
	}
	var m Matrix
	if strings.EqualFold(par.Align, svgValueNone) {
		m = translateMatrix(-vb.MinX*sx, -vb.MinY*sy).Mul(scaleMatrix(sx, sy))
	} else {
		scale := math.Min(sx, sy)
		if par.Slice {
			scale = math.Max(sx, sy)
		}
		extraX := targetW - vb.Width*scale
		extraY := targetH - vb.Height*scale
		alignX, alignY := aspectAlignFactors(par.Align)
		tx := extraX*alignX - vb.MinX*scale
		ty := extraY*alignY - vb.MinY*scale
		m = translateMatrix(tx, ty).Mul(scaleMatrix(scale, scale))
	}
	if !m.isFinite() {
		return IdentityMatrix()
	}
	return m
}

func aspectAlignFactors(align string) (float64, float64) {
	canon, ok := canonicalPreserveAspectAlign(align)
	if !ok || canon == svgValueNone {
		return aspectCenterFactor, aspectCenterFactor
	}
	ax, ay := aspectCenterFactor, aspectCenterFactor
	switch {
	case strings.HasPrefix(canon, "xMin"):
		ax = 0
	case strings.HasPrefix(canon, "xMax"):
		ax = 1
	}
	switch {
	case strings.HasSuffix(canon, "YMin"):
		ay = 0
	case strings.HasSuffix(canon, "YMax"):
		ay = 1
	}
	return ax, ay
}
