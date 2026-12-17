package layout

import (
	"math"
	"strconv"

	"github.com/loov/layout/internal/draw"
)

// Shape is the outline drawn for a node. Layout uses Box for unknown shapes.
type Shape string

// Node shapes. Auto uses the graph default, which is a box with
// rounded corners when it is Auto too.
const (
	Auto    Shape = ""
	None    Shape = "none"
	Box     Shape = "box"
	Square  Shape = "square"
	Circle  Shape = "circle"
	Ellipse Shape = "ellipse"
	// Record draws the label as a table of fields, like Graphviz record:
	// "a|{b|c}|<port> d".
	Record Shape = "record"
	// PointShape is a small filled circle without a label, like Graphviz point;
	// it marks where edges start or meet, such as an automaton's start.
	PointShape Shape = "point"
	// Diamond and Octagon are the polygons of Graphviz diamond and octagon,
	// sized to hold the label inside the slanted sides.
	Diamond Shape = "diamond"
	Octagon Shape = "octagon"
)

// octagonCut is where the slanted sides of an octagon meet its straight
// ones, as a part of its half size from the middle: tan 22.5°, which makes
// a square octagon regular
const octagonCut = 0.41421356

// polygon returns the corners of the outline of a polygon shape, as parts
// of its half size from the middle, clockwise from the top; nil for the
// other shapes
func (shape Shape) polygon() []Vector {
	switch shape {
	case Diamond:
		return []Vector{{0, -1}, {1, 0}, {0, 1}, {-1, 0}}
	case Octagon:
		const c = octagonCut
		return []Vector{{-c, -1}, {c, -1}, {1, -c}, {1, c}, {c, 1}, {-c, 1}, {-1, c}, {-1, -c}}
	}

	return nil
}

// sides calls side with the outward normal n and offset h of every side
// of a polygon from shape.polygon, so that a point v, as parts of the half
// size, is inside when n·v <= h for every side
func sides(corners []Vector, side func(nx, ny, h float64)) {
	for i, a := range corners {
		b := corners[(i+1)%len(corners)]
		nx, ny := float64(b.Y-a.Y), float64(a.X-b.X)
		h := nx*float64(a.X) + ny*float64(a.Y)
		if h < 0 {
			nx, ny, h = -nx, -ny, -h
		}
		side(nx, ny, h)
	}
}

// Splines selects how edge paths are drawn.
type Splines string

// Spline styles for hierarchical routing. The zero value draws rounded
// polylines. Force and pinned layouts join missing paths directly, even
// for SplinesOrtho, with detours around fixed ends. Pinned paths supplied
// by the caller keep their points.
const (
	SplinesRounded  Splines = ""
	SplinesPolyline Splines = "polyline" // straight segments through the path points
	SplinesLine     Splines = "line"     // one straight segment from node to node
	SplinesOrtho    Splines = "ortho"    // horizontal and vertical segments only
)

// RankDir is the direction in which ranks progress.
type RankDir string

// Rank directions; the zero value is TopToBottom.
const (
	TopToBottom RankDir = ""
	LeftToRight RankDir = "LR"
	BottomToTop RankDir = "BT"
	RightToLeft RankDir = "RL"
)

// Sideways reports whether ranks run left or right, as columns.
func (dir RankDir) Sideways() bool { return dir == LeftToRight || dir == RightToLeft }

// LineStyle selects how outlines and edges are stroked.
type LineStyle string

// Line styles; the zero value is a solid line.
const (
	Solid  LineStyle = ""
	Dashed LineStyle = "dashed"
	Dotted LineStyle = "dotted"
	Bold   LineStyle = "bold"
)

// Compass is a point on a node's outline where an edge attaches.
type Compass string

// Compass points; the zero value lets the layout choose.
const (
	CompassAuto Compass = ""
	North       Compass = "n"
	NorthEast   Compass = "ne"
	East        Compass = "e"
	SouthEast   Compass = "se"
	South       Compass = "s"
	SouthWest   Compass = "sw"
	West        Compass = "w"
	NorthWest   Compass = "nw"
	Center      Compass = "c"
)

// Orientation is how a node is turned, see Node.Turns: clockwise by a
// number of quarter turns, after mirroring left to right when Mirrored
// is set, such as Mirrored|Turned90. The zero value is upright.
type Orientation uint8

// Orientations; Mirrored combines with the others.
const (
	Upright   Orientation = 0
	Turned90  Orientation = 1
	Turned180 Orientation = 2
	Turned270 Orientation = 3
	Mirrored  Orientation = 4
)

// Quarters returns the number of quarter turns clockwise.
func (o Orientation) Quarters() int { return int(o & 3) }

// IsMirrored reports whether the node is mirrored left to right before
// it is turned.
func (o Orientation) IsMirrored() bool { return o&Mirrored != 0 }

// Degrees returns how far the node turns clockwise, in degrees.
func (o Orientation) Degrees() int { return 90 * o.Quarters() }

// String returns the orientation as "0", "90", "180" or "270", with an
// "m" in front when mirrored.
func (o Orientation) String() string {
	s := strconv.Itoa(o.Degrees())
	if o.IsMirrored() {
		s = "m" + s
	}
	return s
}

// Turn returns where the compass point c of an upright node is on the
// node turned by o; CompassAuto and Center stay.
func (o Orientation) Turn(c Compass) Compass {
	d, ok := compassDirs[c]
	if !ok || o == Upright {
		return c
	}
	ax, ay := draw.Turn(o).Axes()
	v := [2]int{d[0]*ax[0] + d[1]*ay[0], d[0]*ax[1] + d[1]*ay[1]}
	for c, d := range compassDirs {
		if d == v {
			return c
		}
	}
	return c
}

// compassDirs are the directions of the compass points, y down
var compassDirs = map[Compass][2]int{
	North: {0, -1}, NorthEast: {1, -1}, East: {1, 0}, SouthEast: {1, 1},
	South: {0, 1}, SouthWest: {-1, 1}, West: {-1, 0}, NorthWest: {-1, -1},
}

// Turns are the ways a node may be turned, see Node.Turns.
type Turns uint8

const (
	// TurnQuarter allows a quarter turn either way, 90 or 270 degrees.
	TurnQuarter Turns = 1 << iota
	// TurnHalf allows a half turn, 180 degrees.
	TurnHalf
	// TurnMirror allows mirroring left to right.
	TurnMirror
)

// Orientations returns the orientations turns allow, Upright first.
func (turns Turns) Orientations() []Orientation {
	var out []Orientation
	for _, mirror := range []Orientation{Upright, Mirrored} {
		if mirror == Mirrored && turns&TurnMirror == 0 {
			continue
		}
		for q := range Orientation(4) {
			if q%2 == 1 && turns&TurnQuarter == 0 || q == 2 && turns&TurnHalf == 0 {
				continue
			}
			out = append(out, mirror|q)
		}
	}
	return out
}

// Arrow is the marker drawn at an edge end.
type Arrow string

// Arrow styles; the zero value is a normal arrowhead for directed edges'
// heads and nothing otherwise. Writers draw other values, such as
// Graphviz names without a constant here, as a normal arrowhead.
const (
	ArrowDefault Arrow = ""
	ArrowNormal  Arrow = "normal"
	ArrowNone    Arrow = "none"
	ArrowDot     Arrow = "dot"
	ArrowODot    Arrow = "odot"
	ArrowVee     Arrow = "vee"
)

// Drawn reports whether the arrow draws a marker, that is, whether it is
// neither ArrowDefault nor ArrowNone.
func (a Arrow) Drawn() bool { return a != ArrowDefault && a != ArrowNone }

// Vector is a point or size in the plane.
type Vector struct{ X, Y Length }

// Add returns the component-wise sum of v and o.
func (v Vector) Add(o Vector) Vector { return Vector{X: v.X + o.X, Y: v.Y + o.Y} }

// Sub returns v - o.
func (v Vector) Sub(o Vector) Vector { return Vector{X: v.X - o.X, Y: v.Y - o.Y} }

// Dot returns the dot product of v and o.
func (v Vector) Dot(o Vector) Length { return v.X*o.X + v.Y*o.Y }

// Cross returns the z component of the cross product of v and o.
func (v Vector) Cross(o Vector) Length { return v.X*o.Y - v.Y*o.X }

// Len returns the length of v
func (v Vector) Len() Length { return Length(math.Hypot(float64(v.X), float64(v.Y))) }

// IsZero reports whether v is the zero vector
func (v Vector) IsZero() bool { return v == Vector{} }

// Scale returns v multiplied by f
func (v Vector) Scale(f Length) Vector { return Vector{X: v.X * f, Y: v.Y * f} }

// Unit returns v divided by its length
func (v Vector) Unit() Vector { n := v.Len(); return Vector{X: v.X / n, Y: v.Y / n} }

// vertical reports whether the segment from a to b runs straight up or down
func vertical(a, b Vector) bool { return a.X == b.X }

// horizontal reports whether the segment from a to b runs straight across
func horizontal(a, b Vector) bool { return a.Y == b.Y }

// diagonal reports whether the segment from a to b runs at a slant
func diagonal(a, b Vector) bool { return !vertical(a, b) && !horizontal(a, b) }

// midpoint returns the point halfway between a and b
func midpoint(a, b Vector) Vector { return Vector{X: (a.X + b.X) / 2, Y: (a.Y + b.Y) / 2} }

// simplifyPath drops repeated points of a path, and points in the middle
// of a straight run, which compaction leaves where it lined runs up
func simplifyPath(path Path) Path {
	out := path[:0]
	for i, p := range path {
		if i > 0 && p == out[len(out)-1] && i < len(path)-1 {
			continue
		}
		if n := len(out); n >= 2 && i < len(path) {
			a, b := out[n-2], out[n-1]
			if (vertical(a, b) && vertical(b, p) || horizontal(a, b) && horizontal(b, p)) && a != p {
				out[n-1] = p
				continue
			}
		}
		out = append(out, p)
	}

	return out
}

// Length is a distance in points.
type Length float64

// String hides rounding noise on small drawings. Keep full precision
// where float32 rounding would move a point by more than a millipoint.
func (l Length) String() string {
	bits := 32
	if l.Abs() >= 1<<14 {
		bits = 64
	}
	return strconv.FormatFloat(float64(l), 'f', -1, bits)
}

// rect is the rectangle from Min to Max, as image.Rectangle
type rect struct{ Min, Max Vector }

// emptyRect returns a rect around nothing yet, see add
func emptyRect() rect {
	inf := Length(math.Inf(1))
	return rect{Vector{inf, inf}, Vector{-inf, -inf}}
}

// add grows r to take in o
func (r *rect) add(o rect) {
	if o.Min.X < r.Min.X {
		r.Min.X = o.Min.X
	}
	if o.Min.Y < r.Min.Y {
		r.Min.Y = o.Min.Y
	}
	if o.Max.X > r.Max.X {
		r.Max.X = o.Max.X
	}
	if o.Max.Y > r.Max.Y {
		r.Max.Y = o.Max.Y
	}
}

// point grows r to take in p
func (r *rect) point(p Vector) { r.add(rect{p, p}) }

// empty reports whether r takes in nothing
func (r rect) empty() bool { return r.Min.X > r.Max.X }

// grow returns r grown by pad on every side; a negative pad shrinks it
func (r rect) grow(pad Length) rect {
	return rect{r.Min.Sub(Vector{pad, pad}), r.Max.Add(Vector{pad, pad})}
}

// centeredOffset returns where the i-th of n places spacing apart lies
// from their middle
func centeredOffset(i, n int, spacing Length) Length { return (Length(i) - Length(n-1)/2) * spacing }

// reach returns how far a box of radius around a point reaches from it
// along the unit vector dir
func reach(dir, radius Vector) Length { return dir.X.Abs()*radius.X + dir.Y.Abs()*radius.Y }

// centeredRect returns the rect of radius around at
func centeredRect(at, radius Vector) rect { return rect{at.Sub(radius), at.Add(radius)} }

// corners returns the corners of r, clockwise from Min
func (r rect) corners() []Vector {
	return []Vector{r.Min, {r.Max.X, r.Min.Y}, r.Max, {r.Min.X, r.Max.Y}}
}

// hitByPath reports whether any segment of path intersects r
func (r rect) hitByPath(path Path) bool {
	for a, b := range path.Segments() {
		if r.hitBy(a, b) {
			return true
		}
	}
	return false
}

// pathDistance returns the distance between r and the nearest segment of
// path, infinite for a path without segments.
func (r rect) pathDistance(path Path) float64 {
	best := math.Inf(1)
	for a, b := range path.Segments() {
		best = math.Min(best, r.distance(a, b))
	}
	return best
}

// distance returns the distance between r and segment ab, zero when they
// touch.
func (r rect) distance(a, b Vector) float64 {
	if r.hitBy(a, b) {
		return 0
	}
	pointSegment := func(p, a, b Vector) float64 {
		t, dx, dy := projection(p, a, b)
		return math.Hypot(float64(p.X-a.X)-t*dx, float64(p.Y-a.Y)-t*dy)
	}

	pointRect := func(p Vector) float64 {
		dx := math.Max(0, math.Max(float64(r.Min.X-p.X), float64(p.X-r.Max.X)))
		dy := math.Max(0, math.Max(float64(r.Min.Y-p.Y), float64(p.Y-r.Max.Y)))
		return math.Hypot(dx, dy)
	}
	best := math.Min(pointRect(a), pointRect(b))
	for _, c := range r.corners() {
		best = math.Min(best, pointSegment(c, a, b))
	}
	return best
}

// overlaps reports whether r and o share more than their borders, by
// more than eps
func (r rect) overlaps(o rect, eps Length) bool {
	return r.Min.X < o.Max.X-eps && o.Min.X < r.Max.X-eps && r.Min.Y < o.Max.Y-eps && o.Min.Y < r.Max.Y-eps
}

// Abs returns the absolute value of l
func (l Length) Abs() Length {
	if l < 0 {
		return -l
	}
	return l
}

// Units of Length.
const (
	Point = 1
	Inch  = 72
	Twip  = Inch / 1440.0

	Meter      = 39.3701 * Inch
	Centimeter = Meter * 0.01
	Millimeter = Meter * 0.001
)
