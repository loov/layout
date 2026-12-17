package layout_test

import (
	"testing"

	"github.com/loov/layout"
	"github.com/loov/layout/internal/examples"
)

func TestHierarchicalOptions(t *testing.T) {
	// more iterations and no balancing must still give a valid layout
	graph := examples.Graphs["complex"]()
	l, err := layout.Hierarchical(graph, layout.Options{OrderIterations: 100, NoRankBalance: true})
	if err != nil {
		t.Fatal(err)
	}
	for i, edge := range graph.Edges {
		if len(l.Edges[i].Path) < 2 {
			t.Errorf("edge %v has no path", edge)
		}
	}
}

func TestGraphEdgeLookup(t *testing.T) {
	var g layout.Graph
	e := g.Edge("a", "b")
	if g.Edge("a", "b") != e || g.Edge("b", "a") == e || len(g.Edges) != 2 {
		t.Fatal("unexpected edge lookup")
	}
	g.AddEdge(layout.NewEdge(e.From, e.To))
	if g.Edge("a", "b") != e {
		t.Fatal("expected first parallel edge")
	}
}

func TestEdgeIndex(t *testing.T) {
	g := layout.NewDigraph()
	a, b := g.Node("a"), g.Node("b")
	first := layout.NewEdge(a, b)
	g.AddEdge(first)
	if g.Edge("a", "b") != first {
		t.Fatal("missing added edge")
	}
	other := *g
	other.Edges = append([]*layout.Edge{}, g.Edges...)
	other.Edge("b", "a")
	other.Edge("a", "b")
	second := layout.NewEdge(a, b)
	back := layout.NewEdge(b, a)
	g.Edges = append(g.Edges, second, back)
	if g.Edge("b", "a") != back || g.Edge("a", "b") != first {
		t.Fatal("lost order after append")
	}
	g.Edges = g.Edges[1:]
	if g.Edge("a", "b") != second {
		t.Fatal("lost order after removal")
	}
	second.To = a
	g.ResetEdgeIndex()
	if g.Edge("a", "a") != second || g.Edge("a", "b") == second {
		t.Fatal("stale endpoints")
	}
}
