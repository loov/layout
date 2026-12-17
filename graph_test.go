package layout

import "testing"

func TestGraphReindex(t *testing.T) {
	g := NewGraph()
	a, b := NewNode("a"), NewNode("b")
	g.Nodes = []*Node{a, b}
	e := NewEdge(a, b)
	g.Edges = []*Edge{nil, e}
	g.Reindex()
	if g.Edge("a", "b") != e {
		t.Fatal("lost edge")
	}
	e.From, e.To = b, a
	b.ID = "c"
	g.Reindex()
	if g.Edge("c", "a") != e || g.NodeByID["b"] != nil {
		t.Fatal("stale index")
	}
	if _, err := Hierarchical(g, Options{}); err == nil {
		t.Fatal("layout accepted nil edge")
	}
}

func TestIndependentGraphSlices(t *testing.T) {
	g := NewGraph()
	e := g.Edge("a", "b")
	g.SameRank = [][]*Node{g.Nodes}
	l, err := Hierarchical(g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	g.Nodes[0], g.Nodes[1] = g.Nodes[1], g.Nodes[0]
	if l.Graph.Nodes[0] != e.From || l.Graph.SameRank[0][0] != e.From {
		t.Fatal("drawing followed input reorder")
	}
	l.Graph.Node("c")
	if g.NodeByID["c"] != nil {
		t.Fatal("input shares index")
	}
}
