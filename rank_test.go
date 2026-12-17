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
