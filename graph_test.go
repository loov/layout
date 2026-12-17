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

func TestRepeatedDefinition(t *testing.T) {
	g := NewGraph()
	e := g.Edge("a", "b")
	e.From.Pos = &Vector{}
	e.To.Pos = &Vector{X: 100}
	e.Pos = Path{{X: 16}, {X: 84}}
	g.Node("c").Pos = &Vector{X: 50}
	g.AddEdge(e)
	for _, net := range []string{"", "wire"} {
		e.Net = net
		for _, solve := range []func() (*Layout, error){func() (*Layout, error) { return Hierarchical(g, Options{}) }, func() (*Layout, error) { return Force(g, ForceOptions{}) }} {
			l, err := solve()
			if err != nil {
				t.Fatal(err)
			}
			if len(l.Edge(e).Path) != 2 || (len(l.Edges[1].Path) == 0) != (net != "") || Diagnose(l).EdgeThroughNode != 1 {
				t.Errorf("%q %v %v", net, l.Edges, Diagnose(l))
			}
		}
	}
}

func TestShapeGeometry(t *testing.T) {
	g := NewGraph()
	g.Splines = SplinesOrtho
	g.Shape = PointShape
	a, b := g.Node("a"), g.Node("b")
	a.MinSize = Vector{50, 50}
	b.MinSize = a.MinSize
	l, err := Hierarchical(g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if Diagnose(l).NodeOverlaps != 0 {
		t.Fatal(l.Nodes)
	}
	g.Shape = None
	b.Shape = "unknown"
	a.Pos = &Vector{}
	b.Pos = &Vector{100, 100}
	g.Edge("a", "b")
	l, err = Hierarchical(g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Node(b).Shape != Box || Diagnose(l).Shafts != 0 {
		t.Fatal(l.Nodes, l.Edges)
	}
}
