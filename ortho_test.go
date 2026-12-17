package layout

import (
	"testing"
)

// TestReversedEdgeRunsOnItsOwnChain checks that an edge reversed to
// break a cycle keeps a chain of its own instead of merging into the
// edge the other way, so that it can leave and enter at its own ends.
func TestReversedEdgeRunsOnItsOwnChain(t *testing.T) {
	def := NewDigraph()
	def.EdgePadding = 6
	def.Edge("a", "b").Label = "down"
	def.Edge("b", "a").Label = "up"
	c := newHierComponent(newWorkGraph(def), Options{})
	c.build()
	c.rank()
	down, _ := c.hierEdge(c.graphdef.Edges[0])
	up, reversed := c.hierEdge(c.graphdef.Edges[1])
	if !reversed || down == up || len(up.Chain) == 0 || up.Chain[0] == down.Chain[0] {
		t.Errorf("reversed edge shares the chain of the other: %v %v", down.Chain, up.Chain)
	}
	c.reserveLanes()
	if c.laneCount[down] != 1 || c.laneCount[up] != 1 {
		t.Errorf("separate routes should each reserve one lane, got %v", c.laneCount)
	}
	a, b := down.Chain[0], up.Chain[0]
	x, y := a.Radius.X, b.Radius.X
	c.widenParallel()
	if a.Radius.X != x || b.Radius.X != y {
		t.Error("one lane should leave both chain widths unchanged")
	}
}

func TestRepeatedFlatLane(t *testing.T) {
	g := NewDigraph()
	e := g.Edge("a", "b")
	g.Shape, g.Splines = Box, SplinesOrtho
	g.AddEdge(e)
	g.SameRank = [][]*Node{g.Nodes}
	l, err := Hierarchical(g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range l.Edges {
		if p.Path[0].Y != l.Nodes[0].Center.Y {
			t.Fatalf("repeated edge shifted off center %v", p.Path)
		}
	}
	e.FromPort = East
	l, err = Hierarchical(g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range l.Edges {
		if p.Path[len(p.Path)-1].Y != l.Nodes[1].Center.Y {
			t.Fatalf("repeated ported edge shifted off center %v", p.Path)
		}
	}
}

// TestOrthoTrackCycle routes three edges between two ranks that each enter
// the channel where another leaves it, around a cycle, so that no order of
// single tracks keeps their vertical runs apart: one of them must step
// over on a second track.
func TestOrthoTrackCycle(t *testing.T) {
	def := NewDigraph()
	at := map[string]Vector{"a": {216, 0}, "b": {408, 0}, "c": {344, 0}, "x": {408, 100}, "y": {344, 100}, "z": {216, 100}}
	for _, e := range [][2]string{{"a", "x"}, {"b", "y"}, {"c", "z"}} {
		def.Edge(e[0], e[1])
	}
	graph := newWorkGraph(def)
	for _, node := range graph.Nodes {
		node.Center, node.Radius = at[node.ID], Vector{10, 10}
		node.Shape = Box
	}
	for _, edge := range graph.Edges {
		edge.Path = []Vector{edge.From.BottomCenter(), edge.To.TopCenter()}
	}
	rows := [][2]Length{{-10, 10}, {90, 110}}
	orthoEdges(graph, rows, 10, false)

	// vertical runs of different edges at one x must not overlap
	type run struct {
		edge   *ledge
		x      Length
		y0, y1 Length
	}
	var runs []run
	for _, edge := range graph.Edges {
		for i := 0; i+1 < len(edge.Path); i++ {
			a, b := edge.Path[i], edge.Path[i+1]
			if a.X == b.X && a.Y != b.Y {
				runs = append(runs, run{edge, a.X, min(a.Y, b.Y), max(a.Y, b.Y)})
			}
		}
	}

	for i, a := range runs {
		for _, b := range runs[i+1:] {
			if a.edge != b.edge && (a.x-b.x).Abs() < 5 && a.y0 < b.y1-0.5 && b.y0 < a.y1-0.5 {
				t.Errorf("%v and %v run down x=%v together, %v-%v and %v-%v", a.edge, b.edge, a.x, a.y0, a.y1, b.y0, b.y1)
			}
		}
	}
}

func TestDetour(t *testing.T) {
	for _, tc := range []struct {
		path Path
		want Length
	}{
		{Path{{0, 0}, {0, 50}, {100, 50}, {100, 100}}, 0},                   // jog towards the end
		{Path{{0, 0}, {0, -20}, {100, -20}, {100, 0}}, 2},                   // arc over to a neighbor
		{Path{{0, 0}, {0, 50}, {-30, 50}, {-30, 80}, {0, 80}, {0, 100}}, 8}, // out and back
		{Path{{0, 0}, {0, 150}, {0, 100}}, 50},                              // past the end and back
	} {
		if got := detour(tc.path); got < tc.want-1 || got > tc.want+1 {
			t.Errorf("detour(%v) = %v, want about %v", tc.path, got, tc.want)
		}
	}
}

func TestSteeperCrossingPastPeak(t *testing.T) {
	// segments heading the same way cross steepest at a moderate gap and
	// flatten again beyond it, so hi alone says nothing about reaching it
	got := steeperCrossing(-150, 40, -42, 40, 0, 128)
	if got <= 0 || got >= 128 {
		t.Errorf("got %v, want a move between 0 and 128", got)
	}
}

func TestSideTrackOrder(t *testing.T) {
	for _, side := range []Compass{North, East} {
		g := NewDigraph()
		g.Shape, g.Splines = Box, SplinesOrtho
		e := g.Edge("a", "b")
		n := e.To
		n.FixedSize, n.MinSize = true, Vector{100, 100}
		n.Ports = []Port{{Name: "p", Side: side, Offset: 10}, {Name: "q", Side: side, Offset: 80}}
		if side == North {
			e.ToField = "p"
			f := g.Edge("b", "c")
			f.FromField, f.ToPort = "p", North
			d := g.Node("d")
			g.SameRank = [][]*Node{{n, d}}
			x, _ := Hierarchical(g, Options{NoCompact: true})
			g.Edges[0], g.Edges[1] = g.Edges[1], g.Edges[0]
			y, _ := Hierarchical(g, Options{NoCompact: true})
			if x.Node(d).Center.X != y.Node(d).Center.X {
				t.Errorf("side reservations depend on edge order %v vs %v", x.Node(d), y.Node(d))
			}
		} else {
			f := NewEdge(e.From, e.To)
			g.AddEdge(f)
			e.ToField, f.ToField = "q", "p"
			x, _ := Hierarchical(g, Options{NoCompact: true})
			p, q := x.Edge(f).Path, x.Edge(e).Path
			if p[len(p)-2].X >= q[len(q)-2].X {
				t.Errorf("upper port should turn first %v %v", p, q)
			}
		}
	}
}
