package layout

import (
	"slices"

	"github.com/loov/layout/internal/draw"
)

// Port is a point on the outline of a box shaped node that edges end at
// by its Name, see Edge.FromField, for nodes whose insides the caller
// draws, such as the symbol of a part in a schematic: give the node a
// size with MinSize and FixedSize, and NoLabel.
//
// Side and Offset place the port on the node upright, in the drawing's
// directions whatever the RankDir: on the West, East, North or South
// side, Offset along it from its start, the top end of West and East and
// the left end of North and South. A node that turns, see Node.Turns,
// takes its ports along: turned clockwise a quarter, a port on the West
// side at Offset from the top is on the North side at Offset from the
// right; mirrored left to right, it is on the East side at Offset from
// the top. NodeBox.Ports tells where each port ended up.
//
// Stub keeps the room for a line that long out of the port clear of
// other nodes and edges, as if a short edge ended there, whether or not
// edges end at the port: for a supply or ground symbol drawn there.
type Port struct {
	Name   string
	Side   Compass
	Offset Length
	Stub   Length
}

// PortBox is where a port of a node is in the layout, see Port: its
// point on the outline of the node and the side of the node it is on,
// as turned.
type PortBox struct {
	Name string
	Side Compass
	Pos  Vector
}

// port returns the port of node by name.
func (node *Node) port(name string) (Port, bool) {
	if name == "" {
		return Port{}, false
	}
	i := slices.IndexFunc(node.Ports, func(p Port) bool { return p.Name == name })
	if i < 0 {
		return Port{}, false
	}
	return node.Ports[i], true
}

// at returns where the port is from the middle of a node of half size
// radius as turned by o, and the side it is on then, see Port
func (p Port) at(radius Vector, o Orientation) (Vector, Compass) {
	// the half size upright
	if o.Quarters()%2 == 1 {
		radius.X, radius.Y = radius.Y, radius.X
	}
	var d Vector
	switch p.Side {
	case West:
		d = Vector{-radius.X, p.Offset - radius.Y}
	case East:
		d = Vector{radius.X, p.Offset - radius.Y}
	case North:
		d = Vector{p.Offset - radius.X, -radius.Y}
	default:
		d = Vector{p.Offset - radius.X, radius.Y}
	}
	ax, ay := draw.Turn(o).Axes()
	return Vector{
		d.X*Length(ax[0]) + d.Y*Length(ay[0]),
		d.X*Length(ax[1]) + d.Y*Length(ay[1]),
	}, o.Turn(p.Side)
}

// portPoint anchors a generated edge in drawing coordinates. In the
// rank frame, the loop uses fieldEnd for ports and fields instead.
func (graph *lgraph) portPoint(node *lnode, field string, side Compass, fallback Vector) Vector {
	if p, ok := node.port(field); ok {
		d, _ := p.at(node.Radius, node.orient)
		return node.Center.Add(d)
	}
	if field != "" && node.Shape == Record {
		if d, ok := graph.recordOffset(node, field, node.Radius.Scale(2)); ok {
			if fieldSide(side) == CompassAuto {
				side = boxSide(node, fallback)
			}
			return node.fieldPoint(d, side)
		}
	}
	if side != CompassAuto {
		return node.CompassPoint(side)
	}
	return fallback
}

// reserveStubs grows the nodes with stubs at their ports, see Port.Stub,
// by the longest stub on each side, so that layout keeps the room clear;
// body keeps the node's own half size and shift where its middle is from
// the middle of the grown box, which finishPorts shrinks back to
func (graph *lgraph) reserveStubs(tied bool) {
	for _, node := range graph.Nodes {
		if len(node.Ports) == 0 {
			continue
		}
		node.body = node.Radius
		grow := map[Compass]Length{}
		for _, p := range node.Ports {
			if p.Stub > 0 {
				_, side := p.at(node.Radius, node.orient)
				grow[side] = max(grow[side], p.Stub)
			}
		}
		// Tied ranks align body centers. Reserve the same space on both
		// sides across a rank so shrinking the envelope keeps that center.
		if tied {
			a, b := North, South
			if graph.RankDir.Sideways() {
				a, b = West, East
			}
			size := max(grow[a], grow[b])
			grow[a], grow[b] = size, size
		}
		node.Radius = node.Radius.Add(Vector{(grow[West] + grow[East]) / 2, (grow[North] + grow[South]) / 2})
		node.shift = Vector{(grow[West] - grow[East]) / 2, (grow[North] - grow[South]) / 2}
	}
}

// placePorts restores the node bodies after reserveStubs and places their ports.
func (l *Layout) placePorts(work *lgraph) {
	for i, node := range work.Nodes {
		if len(node.Ports) == 0 {
			continue
		}
		box := &l.Nodes[i]
		if !node.body.IsZero() {
			box.Center = box.Center.Add(node.shift)
			box.Size = node.body.Scale(2)
		}
		for _, p := range node.Ports {
			d, side := p.at(box.Size.Scale(0.5), box.Orientation)
			box.Ports = append(box.Ports, PortBox{Name: p.Name, Side: side, Pos: box.Center.Add(d)})
		}
	}
}

// finishPorts extends routed edges to the ports on the restored bodies.
func finishPorts(l *Layout, work *lgraph) {
	l.placePorts(work)
	if work.Pinned {
		return // layoutPinned uses exact port positions and keeps supplied paths
	}
	for e, edge := range l.Graph.Edges {
		at := &l.Edges[e]
		if len(at.Path) < 2 {
			continue
		}
		if len(edge.From.Ports) == 0 && len(edge.To.Ports) == 0 {
			continue
		}
		path := at.Path
		last := len(path) - 1
		a := l.Node(edge.From).bodyPort(edge.FromField, edge.FromPort, path[0])
		b := l.Node(edge.To).bodyPort(edge.ToField, edge.ToPort, path[last])
		if len(path) == 2 {
			// Moving one end of a straight run must leave the other
			// end at its own port, even for offsets within one cell.
			if l.Graph.Splines == SplinesOrtho && diagonal(a.Pos, b.Pos) {
				across := horizontal(path[0], path[1])
				// Free ends can follow a pin by the rounding error.
				if across && (a.Pos.Y-b.Pos.Y).Abs() < Point {
					if work.Edges[e].freeStart() {
						a.Pos.Y = b.Pos.Y
					}
					if work.Edges[e].freeEnd() {
						b.Pos.Y = a.Pos.Y
					}
				} else if !across && (a.Pos.X-b.Pos.X).Abs() < Point {
					if work.Edges[e].freeStart() {
						a.Pos.X = b.Pos.X
					}
					if work.Edges[e].freeEnd() {
						b.Pos.X = a.Pos.X
					}
				}
				at.Path = portJog(a.Pos, b.Pos, across)
			} else {
				at.Path = Path{a.Pos, b.Pos}
			}
			continue
		}
		if len(path) == 3 && edge.From == edge.To && a.Side == b.Side && a.Pos != b.Pos {
			// The grid merged the two stems into one reversing run.
			mid := path[1]
			path = Path{path[0], mid, mid, path[2]}
		}
		path = attach(path, a.Pos, a.Side)
		if path[len(path)-1] != b.Pos {
			path = path.reversed()
			path = attach(path, b.Pos, b.Side)
			slices.Reverse(path)
		}
		at.Path = path
	}
}

// bodyPort returns the endpoint after removing the space for stubs.
// A free end keeps its place along the original side where possible.
func (box NodeBox) bodyPort(field string, side Compass, p Vector) PortBox {
	if len(box.Ports) == 0 {
		return PortBox{Pos: p}
	}
	if port, ok := box.port(field); ok {
		return port
	}
	if side != CompassAuto {
		side = box.Orientation.Turn(side)
		return PortBox{Side: fieldSide(side), Pos: box.CompassPoint(side)}
	}
	q := Vector{min(max(p.X, box.Left()), box.Right()), min(max(p.Y, box.Top()), box.Bottom())}
	return PortBox{Side: boxSide(box.node(), q), Pos: q}
}

func portJog(a, b Vector, across bool) Path {
	if !diagonal(a, b) {
		return Path{a, b}
	}
	mid := midpoint(a, b)
	if across {
		return Path{a, {mid.X, a.Y}, {mid.X, b.Y}, b}
	}
	return Path{a, {a.X, mid.Y}, {b.X, mid.Y}, b}
}

// port returns where the port of the node is by name.
func (box NodeBox) port(name string) (PortBox, bool) {
	i := slices.IndexFunc(box.Ports, func(p PortBox) bool { return p.Name == name })
	if name == "" || i < 0 {
		return PortBox{}, false
	}
	return box.Ports[i], true
}

// attach returns path starting at p, a port on side of a node: the first
// run of path, out of the side, starts at p, slid onto it when it runs
// within snap of it, as compaction rounds the runs to its grid but not
// the ports, or the path gets runs from p to its start
func attach(path Path, p Vector, side Compass) Path {
	const snap = 1 * Point
	q := path[0]
	if q == p {
		return path
	}
	across := side == West || side == East // the run out of the side is horizontal
	off := q.X - p.X
	if across {
		off = q.Y - p.Y
	}
	level := off.Abs() < snap || across && p.X == q.X || !across && p.Y == q.Y
	out := across && path[1].Y == q.Y || !across && path[1].X == q.X
	switch {
	case level && out:
		path = slices.Clone(path)
		if across {
			path[1].Y = p.Y
		} else {
			path[1].X = p.X
		}
		path[0] = p
		return path
	case !diagonal(p, q):
		return append(Path{p}, path...)
	case across:
		return append(Path{p, {q.X, p.Y}}, path...)
	default:
		return append(Path{p, {p.X, q.Y}}, path...)
	}
}
