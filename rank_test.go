package layout

import (
	"testing"
)

func TestRankLargeWeights(t *testing.T) {
	g := NewDigraph()
	for _, s := range []string{"a", "b", "c"} {
		for _, d := range []string{"x", "y", "z"} {
			g.Edge(s, d)
			e := NewEdge(g.Node(s), g.Node(d))
			e.FromPort = South
			e.Weight = 1e20
			g.AddEdge(e)
		}
	}
	l, err := Hierarchical(g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range l.Nodes {
		if !finite(n.Center.X, n.Center.Y) {
			t.Fatal(n)
		}
	}
}

func TestRankDecimalWeights(t *testing.T) {
	g := NewDigraph()
	a, b := g.Node("a"), g.Node("b")
	for i, w := range []float64{0.1, 0.1, 0.5} {
		e := NewEdge(a, b)
		e.Weight = w
		e.FromPort = []Compass{West, East, South}[i]
		g.AddEdge(e)
	}
	g.Edge("b", "c").Weight = 0.7
	g.Edge("a", "c").MinLen = 4
	var y Length
	for i := range 2 {
		l, err := Hierarchical(g, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if i != 0 && l.Node(b).Center.Y != y {
			t.Fatalf("reordering edges moved b from %v to %v", y, l.Node(b).Center.Y)
		}
		y = l.Node(b).Center.Y
		g.Edges[0], g.Edges[2] = g.Edges[2], g.Edges[0]
	}
}

func TestParallelChainWeights(t *testing.T) {
	g := NewDigraph()
	g.Edge("a", "b").Weight = 3
	g.Edge("b", "a").Weight = 7
	g.Edges[0].MinLen = 3
	c := newHierComponent(newWorkGraph(g), Options{})
	c.build()
	c.rank()
	for _, e := range c.graphdef.Edges {
		h, _ := c.hierEdge(e)
		if got := c.graph.Weight(h.From, h.Chain[0]); got != float32(e.Weight) {
			t.Errorf("weight %v, want %v", got, e.Weight)
		}
	}
}

func TestFlatRoutesByPort(t *testing.T) {
	g := NewDigraph()
	g.Edge("a", "b")
	g.Edge("b", "c")
	e := g.Edge("a", "c")
	e.FromPort, e.ToPort = North, North
	f := NewEdge(e.From, e.To)
	f.FromPort, f.ToPort = NorthEast, NorthWest
	g.AddEdge(f)
	g.SameRank = [][]*Node{g.Nodes}
	l, err := Hierarchical(g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Edge(e).Path[1].Y == l.Edge(f).Path[1].Y {
		t.Fatal("flat arcs share a level")
	}
}

func TestAdjacentParallelPorts(t *testing.T) {
	g := NewDigraph()
	a, b := g.Node("a"), g.Node("b")
	a.Shape, a.Label = Record, "<p> AAA|<q> BBB"
	for _, field := range []string{"p", "q"} {
		e := NewEdge(a, b)
		e.FromField = field
		g.AddEdge(e)
	}
	work := newWorkGraph(g)
	work.assignDefaults()
	work.resolveFields()
	c := newHierComponent(work, Options{})
	c.build()
	c.rank()
	c.fieldPorts()
	if len(c.graph.Ports) != 4 {
		t.Fatalf("port offsets merged: %v", c.graph.Ports)
	}
}

func TestHangingIgnoresInvisibleEdges(t *testing.T) {
	g := NewDigraph()
	g.Splines = SplinesOrtho
	c := g.Node("C")
	c.Shape, c.Label, c.Turns = Record, "<p1> |C|<p2> ", TurnHalf
	lead := g.Edge("in", "chip")
	lead.Net, lead.ToField = "V", "p"
	pin := g.Edge("in", "C")
	pin.Net, pin.ToField = "V", "p1"
	extra := g.Edge("C", "out")
	extra.Invisible, extra.FromField = true, "p2"
	comp := newHierComponent(newWorkGraph(g), Options{})
	comp.build()
	if len(comp.hangs) != 1 {
		t.Fatal("invisible constraint counted as a connected pin")
	}
}

func TestParallelRouteClearance(t *testing.T) {
	g := NewDigraph()
	g.Edge("a", "b").Weight = 3
	g.Edge("b", "a").Weight = 7
	g.Edges[0].MinLen = 3
	work := newWorkGraph(g)
	work.assignDefaults()
	c := newHierComponent(work, Options{})
	c.build()
	c.rank()
	c.order()
	for _, e := range work.Edges {
		h, _ := c.hierEdge(e)
		v := h.Chain[0]
		if got := c.graph.Weight(h.From, v); got != 2*float32(e.Weight) {
			t.Errorf("cost %v, want %v", got, 2*e.Weight)
		}
		gap := float32(work.EdgePadding)
		if c.graph.Room[v.ID] != [2]float32{gap, gap} {
			t.Error("missing room for a turn")
		}
	}
}
