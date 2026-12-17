package layout_test

import (
	"testing"

	"github.com/loov/layout"
)

// TestNetTree draws the edges of a net from one port as a tree: through
// the ranks along one trunk, a repeated edge left out, and dots where
// it branches
func TestNetTree(t *testing.T) {
	g := layout.NewDigraph()
	g.Splines = layout.SplinesOrtho
	s := g.Node("s")
	s.Shape, s.Label = layout.Record, "<o> o|s"
	// p and q push c and d down the ranks
	g.Edge("s", "p")
	g.Edge("p", "q")
	g.Edge("q", "c")
	g.Edge("p", "d")
	var net []*layout.Edge
	for _, to := range []string{"a", "b", "c", "d", "a"} {
		e := layout.NewEdge(s, g.Node(to))
		e.FromField, e.Net = "o", "n"
		g.AddEdge(e)
		net = append(net, e)
	}

	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	path := func(e *layout.Edge) layout.Path { return l.Edge(e).Path }

	if a1 := path(net[4]); len(a1) != 0 {
		t.Errorf("a repeated edge of the net has path %v", a1)
	}

	// c and d cross the rank of p, where the trunk runs
	y := l.Node(g.Node("p")).Center.Y
	xc, okc := crossAt(path(net[2]), y)
	xd, okd := crossAt(path(net[3]), y)
	if !okc || !okd || xc != xd {
		t.Errorf("edges to c and d cross the rank of p at %v and %v, want one trunk", xc, xd)
	}

	if len(l.Junctions) == 0 {
		t.Fatal("no junctions")
	}
	for _, j := range l.Junctions {
		on := 0
		for _, e := range net[:4] {
			if onPath(path(e), j) {
				on++
			}
		}
		if on < 2 {
			t.Errorf("junction %v is on %d edges of the net", j, on)
		}
	}

	if diag := layout.Diagnose(l); diag.EdgeOverlaps > 0 || diag.EdgeThroughNode > 0 {
		t.Errorf("%v\n%v", diag, diag.Details)
	}
}

// crossAt returns the x where the vertical run of path crosses y
func crossAt(path layout.Path, y layout.Length) (layout.Length, bool) {
	for i := 1; i < len(path); i++ {
		a, b := path[i-1], path[i]
		if a.X == b.X && min(a.Y, b.Y) <= y && y <= max(a.Y, b.Y) {
			return a.X, true
		}
	}
	return 0, false
}

// onPath reports whether p lies on an axis-aligned segment of path
func onPath(path layout.Path, p layout.Vector) bool {
	for i := 1; i < len(path); i++ {
		a, b := path[i-1], path[i]
		if a.X == b.X && p.X == a.X && min(a.Y, b.Y) <= p.Y && p.Y <= max(a.Y, b.Y) ||
			a.Y == b.Y && p.Y == a.Y && min(a.X, b.X) <= p.X && p.X <= max(a.X, b.X) {
			return true
		}
	}
	return false
}

// TestNetLoop leaves out the edge of a net between ports that its other
// edges already join, whatever their Net, so its wire doesn't run twice
func TestNetLoop(t *testing.T) {
	g := layout.NewDigraph()
	g.Splines = layout.SplinesOrtho
	for _, id := range []string{"a", "b", "c"} {
		n := g.Node(id)
		n.Shape, n.Label = layout.Record, "<p> p|"+id
	}
	edge := func(from, to, net string) *layout.Edge {
		e := layout.NewEdge(g.Node(from), g.Node(to))
		e.FromField, e.ToField, e.Net = "p", "p", net
		g.AddEdge(e)
		return e
	}
	ab, bc := edge("a", "b", "x"), edge("b", "c", "y")
	ca := edge("c", "a", "x") // a and c are joined through b
	ba := edge("b", "a", "x") // repeats ab

	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	f, err := layout.Force(g, layout.ForceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range []*layout.Layout{l, f} {
		if len(l.Edge(ab).Path) < 2 || len(l.Edge(bc).Path) < 2 {
			t.Errorf("tree edges have no path: %v, %v", l.Edge(ab).Path, l.Edge(bc).Path)
		}
		for _, e := range []*layout.Edge{ca, ba} {
			if p := l.Edge(e).Path; len(p) != 0 {
				t.Errorf("%v closes a loop, has path %v", e, p)
			}
		}
	}
}

// TestDiagnoseWire measures the edges of nets that meet at a port as one
// wire, whatever their Net: their ends meet there on purpose
func TestDiagnoseWire(t *testing.T) {
	g := layout.NewDigraph()
	g.Splines = layout.SplinesOrtho
	for _, id := range []string{"a", "b", "c"} {
		n := g.Node(id)
		n.Shape, n.Label = layout.Record, "<p> p|"+id
	}
	for _, e := range [][3]string{{"a", "c", "x"}, {"b", "c", "y"}} {
		edge := layout.NewEdge(g.Node(e[0]), g.Node(e[1]))
		edge.FromField, edge.ToField, edge.Net = "p", "p", e[2]
		g.AddEdge(edge)
	}
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Wires) != 1 {
		t.Errorf("got %d wires, want 1: %v", len(l.Wires), l.Wires)
	}
	if diag := layout.Diagnose(l); diag.EndOverlaps > 0 || diag.EdgeOverlaps > 0 {
		t.Errorf("%v\n%v", diag, diag.Details)
	}
}

// TestDiagnoseSplitEnds counts a net label that its wire leaves on both
// sides, between the parts it leads to, but not one at the end of it
func TestDiagnoseSplitEnds(t *testing.T) {
	split := func(ax, bx float64) int {
		g := layout.NewDigraph()
		g.RankDir = layout.LeftToRight
		g.Splines = layout.SplinesOrtho
		label := g.Node("L")
		label.Shape = layout.None
		label.Pos = &layout.Vector{X: 0, Y: 0}
		for i, x := range []float64{ax, bx} {
			n := g.Node(string(rune('a' + i)))
			n.Shape, n.Label = layout.Record, "<p> p|"+n.ID
			n.Pos = &layout.Vector{X: layout.Length(x), Y: layout.Length(60 * i)}
			e := layout.NewEdge(label, n)
			e.ToField, e.Net = "p", "n"
			g.AddEdge(e)
		}
		l, err := layout.Hierarchical(g, layout.Options{})
		if err != nil {
			t.Fatal(err)
		}
		d := layout.Diagnose(l)
		t.Log(d, d.Details)
		return d.SplitEnds
	}
	if n := split(-120, 120); n != 1 {
		t.Errorf("label between its parts: split %d, want 1", n)
	}
	if n := split(120, 120); n != 0 {
		t.Errorf("label at the end of its wire: split %d, want 0", n)
	}
}

func TestWireJunction(t *testing.T) {
	west, east := layout.Vector{-80, 0}, layout.Vector{80, 0}
	north, south := layout.Vector{0, -80}, layout.Vector{0, 80}
	for _, branch := range []bool{true, false} {
		g := layout.NewGraph()
		connect := func(from, to string, path layout.Path) {
			e := g.Edge(from, to)
			e.Net = "wire"
			e.From.Pos, e.To.Pos = &path[0], &path[len(path)-1]
			e.Pos = path
		}
		connect("w", "e", layout.Path{west, {}, east})
		if branch {
			connect("w", "n", layout.Path{west, {}, north})
			connect("w", "s", layout.Path{west, {}, south})
		} else {
			// A crossing on the same wire without a branch at the origin.
			connect("w", "n", layout.Path{west, {-80, -80}, north})
			connect("n", "s", layout.Path{north, south})
		}
		l, err := layout.Hierarchical(g, layout.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if branch && (len(l.Junctions) != 1 || !l.Junctions[0].IsZero()) || !branch && len(l.Junctions) != 0 {
			t.Errorf("branch %v: junctions %v", branch, l.Junctions)
		}
	}
}

func TestWireDiagonals(t *testing.T) {
	g := layout.NewGraph()
	a, b, p, q := layout.Vector{0, 0}, layout.Vector{100, 100}, layout.Vector{50, 50}, layout.Vector{50, 100}
	trunk := g.Edge("a", "b")
	branch := g.Edge("a", "c")
	trunk.Net, branch.Net = "net", "net"
	trunk.From.Pos, trunk.To.Pos, branch.To.Pos = &a, &b, &q
	trunk.Pos, branch.Pos = layout.Path{a, b}, layout.Path{a, p, q}
	l, err := layout.Force(g, layout.ForceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Wires) != 1 || len(l.Wires[0].Segments) != 2 || len(l.Junctions) != 1 || l.Junctions[0] != p {
		t.Fatal(l.Wires)
	}
	branch.Net = ""
	trunk.Pos = layout.Path{a, {50, -50}, {100, 0}}
	b = layout.Vector{100, 0}
	l, err = layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if d := layout.Diagnose(l); d.Corners != 2 {
		t.Fatalf("expected one diagonal bend on each edge: %v", d)
	}
}

func TestOmittedNetDiagnostics(t *testing.T) {
	g := layout.NewGraph()
	a, b, c := layout.Vector{1000, 1000}, layout.Vector{1100, 1100}, layout.Vector{1200, 1200}
	g.Node("a").Pos, g.Node("b").Pos, g.Node("c").Pos = &a, &b, &c
	g.Edge("a", "b").Net = "x"
	g.Edge("b", "c").Net = "x"
	run := func() *layout.Layout {
		l, err := layout.Hierarchical(g, layout.Options{})
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	before := run()
	e := g.Edge("a", "c")
	e.Net, e.Label = "x", "unused"
	after := run()
	minA, maxA := before.Bounds()
	minB, maxB := after.Bounds()
	x, y := layout.Diagnose(before), layout.Diagnose(after)
	if minA != minB || maxA != maxB || x.LabelOverlaps != y.LabelOverlaps || x.Unbalance != y.Unbalance {
		t.Fatalf("suppressed connection changed drawing: %v %v, %v %v", minA, minB, x, y)
	}
}

func TestResolvedNetPorts(t *testing.T) {
	g := layout.NewGraph()
	g.Splines = layout.SplinesOrtho
	a := g.Edge("a", "b")
	a.Net = "x"
	a.FromField = "missing"
	b := layout.NewEdge(a.From, a.To)
	b.Net = "x"
	g.AddEdge(b)
	hidden := g.Edge("a", "c")
	hidden.Net = "x"
	hidden.Invisible = true
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Edge(b).Path) > 0 || !l.Edge(a).Merged.IsZero() {
		t.Fatal(l.Edges)
	}
	a.FromPort, b.FromPort = layout.East, layout.West
	l, err = layout.Hierarchical(g, layout.Options{})
	if err != nil || len(l.Edge(b).Path) < 2 {
		t.Fatalf("%v %v", l, err)
	}
}
