package svgpdf

import (
	"math"
	"strconv"
	"strings"

	"github.com/otuschhoff/gofpdf"
)

// Matrix represents an SVG 2D affine transformation in top-down coordinates:
//
//	x' = A*x + C*y + E
//	y' = B*x + D*y + F
type Matrix struct {
	A, B, C, D, E, F float64
}

// IdentityMatrix returns the 2D identity transform.
func IdentityMatrix() Matrix {
	return Matrix{A: 1, D: 1}
}

// IsIdentity reports whether m is effectively the identity matrix.
func (m Matrix) IsIdentity() bool {
	return m.A == 1 && m.B == 0 && m.C == 0 && m.D == 1 && m.E == 0 && m.F == 0
}

// Mul returns m * other (applying other first, then m).
func (m Matrix) Mul(other Matrix) Matrix {
	return Matrix{
		A: m.A*other.A + m.C*other.B,
		B: m.B*other.A + m.D*other.B,
		C: m.A*other.C + m.C*other.D,
		D: m.B*other.C + m.D*other.D,
		E: m.A*other.E + m.C*other.F + m.E,
		F: m.B*other.E + m.D*other.F + m.F,
	}
}

// Apply transforms a 2D point by m.
func (m Matrix) Apply(x, y float64) (float64, float64) {
	return m.A*x + m.C*y + m.E, m.B*x + m.D*y + m.F
}

// ToPDFTransform converts an SVG top-down affine matrix into a gofpdf
// TransformMatrix in PDF bottom-up coordinates for a surface of height pageH
// and unit scale factor unitScale (PDF points per user unit).
func (m Matrix) ToPDFTransform(pageH, unitScale float64) gofpdf.TransformMatrix {
	return gofpdf.TransformMatrix{
		A: m.A,
		B: -m.B,
		C: -m.C,
		D: m.D,
		E: unitScale * (m.C*pageH + m.E),
		F: unitScale * (pageH*(1-m.D) - m.F),
	}
}

func translateMatrix(tx, ty float64) Matrix {
	return Matrix{A: 1, D: 1, E: tx, F: ty}
}

func scaleMatrix(sx, sy float64) Matrix {
	return Matrix{A: sx, D: sy}
}

const (
	matrixArgCount       = 6
	rotateCenterArgCount = 3
	maxSkewTangent       = 1e6
)

func (m Matrix) isFinite() bool {
	return isFiniteFloat(m.A) && isFiniteFloat(m.B) && isFiniteFloat(m.C) &&
		isFiniteFloat(m.D) && isFiniteFloat(m.E) && isFiniteFloat(m.F)
}

func isFiniteFloat(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func rotateMatrix(deg float64) Matrix {
	rad := deg * math.Pi / degreesPerHalfTurn
	cos, sin := math.Cos(rad), math.Sin(rad)
	return Matrix{A: cos, B: sin, C: -sin, D: cos}
}

func skewTangent(deg float64) (float64, bool) {
	t := math.Tan(deg * math.Pi / degreesPerHalfTurn)
	if !isFiniteFloat(t) || math.Abs(t) > maxSkewTangent {
		return 0, false
	}
	return t, true
}

// ParseTransform parses an SVG transform attribute (e.g. "translate(10 20) rotate(45)").
func ParseTransform(raw string) (Matrix, bool) {
	result := IdentityMatrix()
	s := strings.TrimSpace(raw)
	if s == "" {
		return result, false
	}
	parsedAny := false
	for len(s) > 0 {
		open := strings.IndexByte(s, '(')
		if open < 0 {
			break
		}
		closeIdx := strings.IndexByte(s[open+1:], ')')
		if closeIdx < 0 {
			break
		}
		name := strings.ToLower(strings.TrimSpace(s[:open]))
		args := parseNumberList(s[open+1 : open+1+closeIdx])
		if op, ok := buildTransformOp(name, args); ok && op.isFinite() {
			if next := result.Mul(op); next.isFinite() {
				result = next
				parsedAny = true
			}
		}
		s = strings.TrimLeft(s[open+1+closeIdx+1:], " \t\r\n,")
	}
	return result, parsedAny
}

func buildTransformOp(name string, args []float64) (Matrix, bool) {
	switch name {
	case "matrix":
		return buildMatrixOp(args)
	case "translate":
		return buildTranslateOp(args)
	case "scale":
		return buildScaleOp(args)
	case "rotate":
		return buildRotateOp(args)
	case "skewx":
		return buildSkewXOp(args)
	case "skewy":
		return buildSkewYOp(args)
	default:
		return Matrix{}, false
	}
}

func buildMatrixOp(args []float64) (Matrix, bool) {
	if len(args) != matrixArgCount {
		return Matrix{}, false
	}
	return Matrix{A: args[0], B: args[1], C: args[2], D: args[3], E: args[4], F: args[5]}, true
}

func buildTranslateOp(args []float64) (Matrix, bool) {
	if len(args) == 1 {
		return translateMatrix(args[0], 0), true
	}
	if len(args) >= 2 {
		return translateMatrix(args[0], args[1]), true
	}
	return Matrix{}, false
}

func buildScaleOp(args []float64) (Matrix, bool) {
	if len(args) == 1 {
		return scaleMatrix(args[0], args[0]), true
	}
	if len(args) >= 2 {
		return scaleMatrix(args[0], args[1]), true
	}
	return Matrix{}, false
}

func buildSkewXOp(args []float64) (Matrix, bool) {
	if len(args) >= 1 {
		if t, ok := skewTangent(args[0]); ok {
			return Matrix{A: 1, C: t, D: 1}, true
		}
	}
	return Matrix{}, false
}

func buildSkewYOp(args []float64) (Matrix, bool) {
	if len(args) >= 1 {
		if t, ok := skewTangent(args[0]); ok {
			return Matrix{A: 1, B: t, D: 1}, true
		}
	}
	return Matrix{}, false
}

func buildRotateOp(args []float64) (Matrix, bool) {
	if len(args) == 1 {
		return rotateMatrix(args[0]), true
	}
	if len(args) >= rotateCenterArgCount {
		cx, cy := args[1], args[2]
		return translateMatrix(cx, cy).Mul(rotateMatrix(args[0])).Mul(translateMatrix(-cx, -cy)), true
	}
	return Matrix{}, false
}

// parseNumberList extracts whitespace- or comma-separated floating-point numbers.
func parseNumberList(raw string) []float64 {
	nums, _ := parseNumberListBounded(raw, 0)
	return nums
}

// parseNumberListBounded extracts floating-point numbers up to maxCount
// (unbounded when maxCount <= 0), reporting exceeded=true if more tokens exist.
func parseNumberListBounded(raw string, maxCount int) ([]float64, bool) {
	out := make([]float64, 0, 8)
	i := 0
	for i < len(raw) {
		i = skipSeparators(raw, i)
		if i >= len(raw) {
			break
		}
		num, next, ok := scanFloatToken(raw, i)
		if !ok {
			i++
			continue
		}
		if maxCount > 0 && len(out) >= maxCount {
			return nil, true
		}
		out = append(out, num)
		i = next
	}
	return out, false
}

func skipSeparators(s string, i int) int {
	for i < len(s) {
		ch := s[i]
		if ch != ' ' && ch != '\t' && ch != '\r' && ch != '\n' && ch != ',' {
			break
		}
		i++
	}
	return i
}

// scanFloatToken scans a single SVG/CSS floating-point number starting at s[i],
// handling concatenated signs ("10-5") and consecutive decimals ("1.2.3").
func scanFloatToken(s string, i int) (float64, int, bool) {
	start := i
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	intEnd := scanDigits(s, i)
	digits := intEnd > i
	i = intEnd
	if i < len(s) && s[i] == '.' {
		fracStart := i + 1
		i = scanDigits(s, fracStart)
		digits = digits || i > fracStart
	}
	if !digits {
		return 0, start, false
	}
	i = scanExponent(s, i)
	val, err := strconv.ParseFloat(s[start:i], 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, start, false
	}
	return val, i, true
}

func scanDigits(s string, i int) int {
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return i
}

func scanExponent(s string, i int) int {
	if i >= len(s) || (s[i] != 'e' && s[i] != 'E') {
		return i
	}
	expPos := i + 1
	if expPos < len(s) && (s[expPos] == '+' || s[expPos] == '-') {
		expPos++
	}
	expDigits := expPos
	for expDigits < len(s) && s[expDigits] >= '0' && s[expDigits] <= '9' {
		expDigits++
	}
	if expDigits > expPos {
		return expDigits
	}
	return i
}
