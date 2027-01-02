package svgpdf

import (
	"fmt"
	"math"
)

type segKind int

const (
	segMove segKind = iota
	segLine
	segCubic
	segClose
)

// pathSegment is a normalized PDF-ready path command (move, line, cubic Bezier,
// or close) in SVG user coordinates.
type pathSegment struct {
	kind   segKind
	x0, y0 float64 // control point 1 (for segCubic)
	x1, y1 float64 // control point 2 (for segCubic)
	x, y   float64 // endpoint
}

type pathParser struct {
	src        string
	pos        int
	maxCmds    int
	cmdCount   int
	segs       []pathSegment
	curX, curY float64
	subX, subY float64
	lastCtrlX  float64
	lastCtrlY  float64
	lastCmd    byte
}

// parsePathData parses an SVG <path d="..."> string into normalized PDF path
// segments, enforcing maxCommands to guard against pathological inputs.
func parsePathData(d string, maxCommands int) ([]pathSegment, error) {
	if maxCommands <= 0 {
		maxCommands = DefaultLimits().MaxPathCommands
	}
	p := &pathParser{src: d, maxCmds: maxCommands}
	var cmd byte
	for {
		p.pos = skipSeparators(p.src, p.pos)
		if p.pos >= len(p.src) {
			break
		}
		if isPathCommand(p.src[p.pos]) {
			nextCmd := p.src[p.pos]
			if p.cmdCount == 0 && nextCmd != 'M' && nextCmd != 'm' {
				return nil, fmt.Errorf("svg path: initial command must be moveto at offset %d", p.pos)
			}
			cmd = nextCmd
			p.pos++
		} else if cmd == 0 {
			return nil, fmt.Errorf("svg path: expected command at offset %d", p.pos)
		}
		if err := p.execCommand(cmd); err != nil {
			return nil, err
		}
		cmd = implicitNextCommand(cmd)
	}
	return p.segs, nil
}

func isPathCommand(ch byte) bool {
	switch ch {
	case 'M', 'm', 'L', 'l', 'H', 'h', 'V', 'v',
		'C', 'c', 'S', 's', 'Q', 'q', 'T', 't',
		'A', 'a', 'Z', 'z':
		return true
	default:
		return false
	}
}

func implicitNextCommand(cmd byte) byte {
	switch cmd {
	case 'M':
		return 'L'
	case 'm':
		return 'l'
	case 'Z', 'z':
		return 0
	default:
		return cmd
	}
}

func (p *pathParser) bumpCommands() error {
	p.cmdCount++
	if p.cmdCount > p.maxCmds {
		return fmt.Errorf("svg path command limit exceeded: limit=%d", p.maxCmds)
	}
	return nil
}

func (p *pathParser) nextFloat() (float64, bool) {
	p.pos = skipSeparators(p.src, p.pos)
	if p.pos >= len(p.src) {
		return 0, false
	}
	val, next, ok := scanFloatToken(p.src, p.pos)
	if !ok {
		return 0, false
	}
	p.pos = next
	return val, true
}

func (p *pathParser) nextFlag() (bool, bool) {
	p.pos = skipSeparators(p.src, p.pos)
	if p.pos >= len(p.src) {
		return false, false
	}
	ch := p.src[p.pos]
	if ch != '0' && ch != '1' {
		return false, false
	}
	p.pos++
	return ch == '1', true
}

func (p *pathParser) execCommand(cmd byte) error {
	if err := p.bumpCommands(); err != nil {
		return err
	}
	rel := cmd >= 'a' && cmd <= 'z'
	upper := cmd
	if rel {
		upper = cmd - 'a' + 'A'
	}
	if handled, err := p.execLinearCmd(upper, rel); handled {
		return err
	}
	if handled, err := p.execCurveCmd(upper, rel); handled {
		return err
	}
	return fmt.Errorf("svg path: unsupported command %q", cmd)
}

func (p *pathParser) execLinearCmd(upper byte, rel bool) (bool, error) {
	switch upper {
	case 'M':
		return true, p.execMove(rel)
	case 'L':
		return true, p.execLine(rel)
	case 'H':
		return true, p.execHoriz(rel)
	case 'V':
		return true, p.execVert(rel)
	case 'Z':
		p.execClose()
		return true, nil
	default:
		return false, nil
	}
}

func (p *pathParser) execCurveCmd(upper byte, rel bool) (bool, error) {
	switch upper {
	case 'C':
		return true, p.execCubic(rel)
	case 'S':
		return true, p.execSmoothCubic(rel)
	case 'Q':
		return true, p.execQuad(rel)
	case 'T':
		return true, p.execSmoothQuad(rel)
	case 'A':
		return true, p.execArc(rel)
	default:
		return false, nil
	}
}

func (p *pathParser) execMove(rel bool) error {
	x, ok1 := p.nextFloat()
	y, ok2 := p.nextFloat()
	if !ok1 || !ok2 {
		return fmt.Errorf("svg path: incomplete move command at offset %d", p.pos)
	}
	if rel {
		x += p.curX
		y += p.curY
	}
	p.curX, p.curY = x, y
	p.subX, p.subY = x, y
	p.lastCmd = 'M'
	p.segs = append(p.segs, pathSegment{kind: segMove, x: x, y: y})
	return nil
}

func (p *pathParser) execLine(rel bool) error {
	x, ok1 := p.nextFloat()
	y, ok2 := p.nextFloat()
	if !ok1 || !ok2 {
		return fmt.Errorf("svg path: incomplete line command at offset %d", p.pos)
	}
	if rel {
		x += p.curX
		y += p.curY
	}
	p.curX, p.curY = x, y
	p.lastCmd = 'L'
	p.segs = append(p.segs, pathSegment{kind: segLine, x: x, y: y})
	return nil
}

func (p *pathParser) execHoriz(rel bool) error {
	x, ok := p.nextFloat()
	if !ok {
		return fmt.Errorf("svg path: incomplete H command at offset %d", p.pos)
	}
	if rel {
		x += p.curX
	}
	p.curX = x
	p.lastCmd = 'H'
	p.segs = append(p.segs, pathSegment{kind: segLine, x: p.curX, y: p.curY})
	return nil
}

func (p *pathParser) execVert(rel bool) error {
	y, ok := p.nextFloat()
	if !ok {
		return fmt.Errorf("svg path: incomplete V command at offset %d", p.pos)
	}
	if rel {
		y += p.curY
	}
	p.curY = y
	p.lastCmd = 'V'
	p.segs = append(p.segs, pathSegment{kind: segLine, x: p.curX, y: p.curY})
	return nil
}

func (p *pathParser) execCubic(rel bool) error {
	x1, ok1 := p.nextFloat()
	y1, ok2 := p.nextFloat()
	x2, ok3 := p.nextFloat()
	y2, ok4 := p.nextFloat()
	x, ok5 := p.nextFloat()
	y, ok6 := p.nextFloat()
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 {
		return fmt.Errorf("svg path: incomplete C command at offset %d", p.pos)
	}
	if rel {
		x1 += p.curX
		y1 += p.curY
		x2 += p.curX
		y2 += p.curY
		x += p.curX
		y += p.curY
	}
	p.segs = append(p.segs, pathSegment{kind: segCubic, x0: x1, y0: y1, x1: x2, y1: y2, x: x, y: y})
	p.lastCtrlX, p.lastCtrlY = x2, y2
	p.curX, p.curY = x, y
	p.lastCmd = 'C'
	return nil
}

func (p *pathParser) execSmoothCubic(rel bool) error {
	x2, ok1 := p.nextFloat()
	y2, ok2 := p.nextFloat()
	x, ok3 := p.nextFloat()
	y, ok4 := p.nextFloat()
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return fmt.Errorf("svg path: incomplete S command at offset %d", p.pos)
	}
	if rel {
		x2 += p.curX
		y2 += p.curY
		x += p.curX
		y += p.curY
	}
	x1, y1 := p.curX, p.curY
	if p.lastCmd == 'C' || p.lastCmd == 'S' {
		x1 = 2*p.curX - p.lastCtrlX
		y1 = 2*p.curY - p.lastCtrlY
	}
	p.segs = append(p.segs, pathSegment{kind: segCubic, x0: x1, y0: y1, x1: x2, y1: y2, x: x, y: y})
	p.lastCtrlX, p.lastCtrlY = x2, y2
	p.curX, p.curY = x, y
	p.lastCmd = 'S'
	return nil
}

func (p *pathParser) execQuad(rel bool) error {
	qx, ok1 := p.nextFloat()
	qy, ok2 := p.nextFloat()
	x, ok3 := p.nextFloat()
	y, ok4 := p.nextFloat()
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return fmt.Errorf("svg path: incomplete Q command at offset %d", p.pos)
	}
	if rel {
		qx += p.curX
		qy += p.curY
		x += p.curX
		y += p.curY
	}
	p.appendQuadAsCubic(qx, qy, x, y)
	p.lastCtrlX, p.lastCtrlY = qx, qy
	p.curX, p.curY = x, y
	p.lastCmd = 'Q'
	return nil
}

func (p *pathParser) execSmoothQuad(rel bool) error {
	x, ok1 := p.nextFloat()
	y, ok2 := p.nextFloat()
	if !ok1 || !ok2 {
		return fmt.Errorf("svg path: incomplete T command at offset %d", p.pos)
	}
	if rel {
		x += p.curX
		y += p.curY
	}
	qx, qy := p.curX, p.curY
	if p.lastCmd == 'Q' || p.lastCmd == 'T' {
		qx = 2*p.curX - p.lastCtrlX
		qy = 2*p.curY - p.lastCtrlY
	}
	p.appendQuadAsCubic(qx, qy, x, y)
	p.lastCtrlX, p.lastCtrlY = qx, qy
	p.curX, p.curY = x, y
	p.lastCmd = 'T'
	return nil
}

const (
	quadraticToCubicFactor = 2.0 / 3.0
	arcCubicKappaFactor    = 4.0 / 3.0
	arcQuarterDivisor      = 4.0
)

func (p *pathParser) appendQuadAsCubic(qx, qy, x, y float64) {
	c1x := p.curX + quadraticToCubicFactor*(qx-p.curX)
	c1y := p.curY + quadraticToCubicFactor*(qy-p.curY)
	c2x := x + quadraticToCubicFactor*(qx-x)
	c2y := y + quadraticToCubicFactor*(qy-y)
	p.segs = append(p.segs, pathSegment{kind: segCubic, x0: c1x, y0: c1y, x1: c2x, y1: c2y, x: x, y: y})
}

func (p *pathParser) execArc(rel bool) error {
	rx, ok1 := p.nextFloat()
	ry, ok2 := p.nextFloat()
	rot, ok3 := p.nextFloat()
	largeArc, ok4 := p.nextFlag()
	sweep, ok5 := p.nextFlag()
	x, ok6 := p.nextFloat()
	y, ok7 := p.nextFloat()
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 || !ok7 {
		return fmt.Errorf("svg path: incomplete A command at offset %d", p.pos)
	}
	if rel {
		x += p.curX
		y += p.curY
	}
	arcSegs := arcToCubicSegments(p.curX, p.curY, rx, ry, rot, largeArc, sweep, x, y)
	p.segs = append(p.segs, arcSegs...)
	p.curX, p.curY = x, y
	p.lastCmd = 'A'
	return nil
}

func (p *pathParser) execClose() {
	p.segs = append(p.segs, pathSegment{kind: segClose})
	p.curX, p.curY = p.subX, p.subY
	p.lastCmd = 'Z'
}

// arcToCubicSegments converts an SVG elliptical arc from (x1, y1) to (x2, y2)
// into one or more cubic Bezier segments per SVG 1.1 F.6.5/F.6.6.
func arcToCubicSegments(x1, y1, rx, ry, xAxisRotDeg float64, largeArc, sweep bool, x2, y2 float64) []pathSegment {
	if x1 == x2 && y1 == y2 {
		return nil
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx < 1e-9 || ry < 1e-9 {
		return []pathSegment{{kind: segLine, x: x2, y: y2}}
	}

	phi := xAxisRotDeg * math.Pi / degreesPerHalfTurn
	cosPhi, sinPhi := math.Cos(phi), math.Sin(phi)
	dx2 := (x1 - x2) / 2
	dy2 := (y1 - y2) / 2
	x1p := cosPhi*dx2 + sinPhi*dy2
	y1p := -sinPhi*dx2 + cosPhi*dy2

	rx, ry = scaleArcRadii(rx, ry, x1p, y1p)
	cxp, cyp := arcCenterPrime(rx, ry, x1p, y1p, largeArc, sweep)
	cx := cosPhi*cxp - sinPhi*cyp + (x1+x2)/2
	cy := sinPhi*cxp + cosPhi*cyp + (y1+y2)/2

	theta1 := vectorAngle(1, 0, (x1p-cxp)/rx, (y1p-cyp)/ry)
	dTheta := vectorAngle((x1p-cxp)/rx, (y1p-cyp)/ry, (-x1p-cxp)/rx, (-y1p-cyp)/ry)
	if !sweep && dTheta > 0 {
		dTheta -= 2 * math.Pi
	} else if sweep && dTheta < 0 {
		dTheta += 2 * math.Pi
	}

	return splitArcToCubics(cx, cy, rx, ry, cosPhi, sinPhi, theta1, dTheta)
}

func scaleArcRadii(rx, ry, x1p, y1p float64) (float64, float64) {
	u := x1p / rx
	v := y1p / ry
	lambda := u*u + v*v
	if lambda > 1.0 && isFiniteFloat(lambda) {
		scale := math.Sqrt(lambda)
		if scaledRX, scaledRY := rx*scale, ry*scale; isFiniteFloat(scaledRX) && isFiniteFloat(scaledRY) {
			return scaledRX, scaledRY
		}
	}
	return rx, ry
}

func arcCenterPrime(rx, ry, x1p, y1p float64, largeArc, sweep bool) (float64, float64) {
	u := x1p / rx
	v := y1p / ry
	denom := u*u + v*v
	if !isFiniteFloat(denom) || denom <= 0 || denom >= 1 {
		return 0, 0
	}
	coef := math.Sqrt((1 - denom) / denom)
	if largeArc == sweep {
		coef = -coef
	}
	return coef * (rx * v), coef * (-ry * u)
}

func vectorAngle(ux, uy, vx, vy float64) float64 {
	dot := ux*vx + uy*vy
	mag := math.Hypot(ux, uy) * math.Hypot(vx, vy)
	if mag == 0 {
		return 0
	}
	ratio := dot / mag
	if ratio > 1 {
		ratio = 1
	} else if ratio < -1 {
		ratio = -1
	}
	angle := math.Acos(ratio)
	if ux*vy-uy*vx < 0 {
		angle = -angle
	}
	return angle
}

const maxArcCubicSegments = 16

func splitArcToCubics(cx, cy, rx, ry, cosPhi, sinPhi, theta1, dTheta float64) []pathSegment {
	if math.IsNaN(dTheta) || math.IsInf(dTheta, 0) || math.IsNaN(theta1) || math.IsInf(theta1, 0) {
		return nil
	}
	rawSegs := math.Ceil(math.Abs(dTheta) / (math.Pi / 2))
	if math.IsNaN(rawSegs) || math.IsInf(rawSegs, 0) || rawSegs > maxArcCubicSegments {
		rawSegs = maxArcCubicSegments
	}
	nSegs := max(int(rawSegs), 1)
	delta := dTheta / float64(nSegs)
	alpha := arcCubicKappaFactor * math.Tan(delta/arcQuarterDivisor)
	out := make([]pathSegment, 0, nSegs)

	for i := range nSegs {
		t1 := theta1 + float64(i)*delta
		t2 := t1 + delta
		cos1, sin1 := math.Cos(t1), math.Sin(t1)
		cos2, sin2 := math.Cos(t2), math.Sin(t2)

		p1x, p1y := arcPoint(cx, cy, rx, ry, cosPhi, sinPhi, cos1-alpha*sin1, sin1+alpha*cos1)
		p2x, p2y := arcPoint(cx, cy, rx, ry, cosPhi, sinPhi, cos2+alpha*sin2, sin2-alpha*cos2)
		ex, ey := arcPoint(cx, cy, rx, ry, cosPhi, sinPhi, cos2, sin2)
		out = append(out, pathSegment{kind: segCubic, x0: p1x, y0: p1y, x1: p2x, y1: p2y, x: ex, y: ey})
	}
	return out
}

func arcPoint(cx, cy, rx, ry, cosPhi, sinPhi, ux, uy float64) (float64, float64) {
	return cx + cosPhi*rx*ux - sinPhi*ry*uy, cy + sinPhi*rx*ux + cosPhi*ry*uy
}
