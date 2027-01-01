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
	pointsPerPica     = 12.0
	remSuffixLen      = 3
)

// parseLength parses an SVG/CSS length into PDF points (1px = 0.75pt at 96dpi,
// unitless = 1 user unit). Percentages resolve against ref when ref > 0.
func parseLength(raw string, ref float64) (float64, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false
	}
	lower := strings.ToLower(trimmed)
	if strings.HasSuffix(lower, "%") {
		v, err := strconv.ParseFloat(strings.TrimSpace(lower[:len(lower)-1]), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
		if ref > 0 {
			return v * ref / percentDivisor, true
		}
		return v / percentDivisor, true
	}
	factor, numPart := splitLengthUnit(lower)
	v, err := strconv.ParseFloat(strings.TrimSpace(numPart), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v * factor, true
}

func splitLengthUnit(lower string) (float64, string) {
	if strings.HasSuffix(lower, "rem") {
		return defaultFontSizePt, lower[:len(lower)-remSuffixLen]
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
	case "pc", "em":
		return pointsPerPica, lower[:len(lower)-2]
	default:
		return 1.0, lower
	}
}

// parseUserCoord parses an SVG coordinate in user units (unitless values stay
// 1:1 in viewBox space; physical units convert to points; percentages resolve
// against ref).
func parseUserCoord(raw string, ref float64) (float64, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false
	}
	lower := strings.ToLower(trimmed)
	if strings.HasSuffix(lower, "%") {
		v, err := strconv.ParseFloat(strings.TrimSpace(lower[:len(lower)-1]), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
		return v * ref / percentDivisor, true
	}
	if strings.HasSuffix(lower, "px") {
		v, err := strconv.ParseFloat(strings.TrimSpace(lower[:len(lower)-2]), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
		return v, true
	}
	return parseLength(trimmed, ref)
}

const viewBoxValueCount = 4

func parseViewBox(raw string) ViewBox {
	nums, exceeded := parseNumberListBounded(raw, viewBoxValueCount)
	if exceeded || len(nums) != viewBoxValueCount || nums[2] <= 0 || nums[3] <= 0 {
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
		return PreserveAspectRatio{Align: "xMidYMid"}
	}
	idx := 0
	if fields[0] == "defer" {
		idx = 1
	}
	if idx >= len(fields) {
		return PreserveAspectRatio{Align: "xMidYMid"}
	}
	par := PreserveAspectRatio{Align: fields[idx]}
	if idx+1 < len(fields) && strings.EqualFold(fields[idx+1], "slice") {
		par.Slice = true
	}
	return par
}

// computeViewBoxTransform computes the affine transform mapping viewBox coords
// into the target viewport [0, targetW] x [0, targetH].
func computeViewBoxTransform(vb ViewBox, par PreserveAspectRatio, targetW, targetH float64) Matrix {
	if !vb.Valid || vb.Width <= 0 || vb.Height <= 0 || targetW <= 0 || targetH <= 0 {
		return IdentityMatrix()
	}
	sx := targetW / vb.Width
	sy := targetH / vb.Height
	if strings.EqualFold(par.Align, "none") {
		return translateMatrix(-vb.MinX*sx, -vb.MinY*sy).Mul(scaleMatrix(sx, sy))
	}
	scale := math.Min(sx, sy)
	if par.Slice {
		scale = math.Max(sx, sy)
	}
	extraX := targetW - vb.Width*scale
	extraY := targetH - vb.Height*scale
	alignX, alignY := aspectAlignFactors(par.Align)
	tx := extraX*alignX - vb.MinX*scale
	ty := extraY*alignY - vb.MinY*scale
	return translateMatrix(tx, ty).Mul(scaleMatrix(scale, scale))
}

func aspectAlignFactors(align string) (float64, float64) {
	ax, ay := 0.5, 0.5
	switch {
	case strings.HasPrefix(align, "xMin"):
		ax = 0
	case strings.HasPrefix(align, "xMax"):
		ax = 1
	}
	switch {
	case strings.HasSuffix(align, "YMin"):
		ay = 0
	case strings.HasSuffix(align, "YMax"):
		ay = 1
	}
	return ax, ay
}
