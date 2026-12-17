package layout_test

import (
	"math"
	"testing"

	"github.com/loov/layout"
)

// TestValidateNumbers checks that layouts reject numbers that would turn
// into non-finite coordinates or runaway ranks.
func TestValidateNumbers(t *testing.T) {
	nan, inf := layout.Length(math.NaN()), layout.Length(math.Inf(1))
	for name, spoil := range map[string]func(*layout.Graph){
		"line height":   func(g *layout.Graph) { g.LineHeight = nan },
		"font size":     func(g *layout.Graph) { g.FontSize = inf },
		"node padding":  func(g *layout.Graph) { g.NodePadding = nan },
		"row padding":   func(g *layout.Graph) { g.RowPadding = inf },
		"edge padding":  func(g *layout.Graph) { g.EdgePadding = nan },
		"node size":     func(g *layout.Graph) { g.Nodes[0].MinSize.X = inf },
		"node font":     func(g *layout.Graph) { g.Nodes[0].FontSize = nan },
		"node line":     func(g *layout.Graph) { g.Nodes[0].LineWidth = inf },
		"port offset":   func(g *layout.Graph) { g.Nodes[0].Ports = []layout.Port{{Offset: nan}} },
		"port stub":     func(g *layout.Graph) { g.Nodes[0].Ports = []layout.Port{{Stub: inf}} },
		"pinned center": func(g *layout.Graph) { g.Nodes[0].Pos = &layout.Vector{X: 0, Y: nan} },
		"pinned path":   func(g *layout.Graph) { g.Edges[0].Pos = []layout.Vector{{0, 0}, {inf, 0}} },
		"pinned label":  func(g *layout.Graph) { g.Edges[0].LabelPos = &layout.Vector{X: nan} },
		"edge weight":   func(g *layout.Graph) { g.Edges[0].Weight = math.NaN() },
		"edge font":     func(g *layout.Graph) { g.Edges[0].FontSize = inf },
		"edge line":     func(g *layout.Graph) { g.Edges[0].LineWidth = nan },
		"edge minlen":   func(g *layout.Graph) { g.Edges[0].MinLen = 100000000 },
	} {
		for _, lay := range []func(*layout.Graph) error{
			func(g *layout.Graph) error { _, err := layout.Hierarchical(g, layout.Options{}); return err },
			func(g *layout.Graph) error { _, err := layout.Force(g, layout.ForceOptions{}); return err },
		} {
			graph := layout.NewDigraph()
			graph.Edge("a", "b")
			spoil(graph)
			if err := lay(graph); err == nil {
				t.Errorf("%s: no error", name)
			}
		}
	}
}

func TestHierarchicalErrors(t *testing.T) {
	graph := layout.NewDigraph()
	stray := layout.NewNode("stray")
	graph.AddEdge(layout.NewEdge(graph.Node("A"), stray))
	if _, err := layout.Hierarchical(graph, layout.Options{}); err == nil {
		t.Error("expected an error for an edge to a node outside the graph")
	}
	graph = layout.NewDigraph()
	graph.AddEdge(&layout.Edge{From: graph.Node("A")})
	if _, err := layout.Hierarchical(graph, layout.Options{}); err == nil {
		t.Error("expected an error for a nil endpoint")
	}
}

func TestLayoutInputs(t *testing.T) {
	for name, spoil := range map[string]func(*layout.Graph){
		"duplicate node":    func(g *layout.Graph) { g.Nodes = append(g.Nodes, g.Nodes[0]) },
		"duplicate cluster": func(g *layout.Graph) { c := &layout.Cluster{Nodes: g.Nodes}; g.Clusters = []*layout.Cluster{c, c} },
		"integer size":      func(g *layout.Graph) { g.Nodes[0].MinSize.X = 3e9 },
		"overflowing bounds": func(g *layout.Graph) {
			g.Nodes[0].Pos = &layout.Vector{X: -1e308}
			g.Nodes[1].Pos = &layout.Vector{X: 1e308}
			g.Edges[0].Label = ""
		},
		"large size":    func(g *layout.Graph) { g.Nodes[0].MinSize.X = 1e40 },
		"large stub":    func(g *layout.Graph) { g.Nodes[0].Ports = []layout.Port{{Name: "p", Side: layout.East, Stub: 1e40}} },
		"large padding": func(g *layout.Graph) { g.RowPadding = 1e40 },
		"measurement": func(g *layout.Graph) {
			g.MeasureText = func(string, string, layout.Length) layout.Length { return layout.Length(math.NaN()) }
		},
	} {
		g := layout.NewDigraph()
		g.Edge("a", "b").Label = "edge"
		spoil(g)
		if _, err := layout.Hierarchical(g, layout.Options{}); err == nil {
			t.Errorf("%s accepted by Hierarchical", name)
		}
		if _, err := layout.Force(g, layout.ForceOptions{}); err == nil {
			t.Errorf("%s accepted by Force", name)
		}
	}
	for _, h := range []layout.Length{0, -1} {
		g := layout.NewGraph()
		g.Edge("a", "b")
		g.LineHeight = h
		a, err := layout.Force(g, layout.ForceOptions{})
		if err != nil {
			t.Fatal(err)
		}
		b, err := layout.Hierarchical(g, layout.Options{})
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range []*layout.Layout{a, b} {
			if l.Graph.LineHeight <= 0 || l.Nodes[0].Size.X <= 0 || math.IsNaN(float64(l.Nodes[0].Center.X)) {
				t.Fatalf("invalid geometry %v", l.Nodes)
			}
		}
	}
}

func TestClusterMembership(t *testing.T) {
	g := layout.NewGraph()
	a, b, c := g.Node("a"), g.Node("b"), g.Node("c")
	x := &layout.Cluster{Nodes: []*layout.Node{a, b}}
	y := &layout.Cluster{Nodes: []*layout.Node{b, c}}
	g.Clusters = []*layout.Cluster{x, y}
	if _, err := layout.Hierarchical(g, layout.Options{}); err == nil {
		t.Fatal("overlapping siblings")
	}
	y.Parent = x
	if _, err := layout.Hierarchical(g, layout.Options{}); err == nil {
		t.Fatal("missing parent member")
	}
	x.Nodes = g.Nodes
	if _, err := layout.Hierarchical(g, layout.Options{}); err != nil {
		t.Fatal(err)
	}
}

func TestDerivedLimits(t *testing.T) {
	g := layout.NewGraph()
	a := g.Node("root")
	prev := a
	for i := range 50 {
		n := layout.NewNode("")
		g.AddNode(n)
		e := layout.NewEdge(prev, n)
		e.MinLen = layout.MaxMinLen
		g.AddEdge(e)
		if i > 0 {
			g.AddEdge(layout.NewEdge(a, n))
		}
		prev = n
	}
	if _, err := layout.Hierarchical(g, layout.Options{}); err == nil {
		t.Fatal("unbounded virtual chains")
	}
	g = layout.NewGraph()
	for _, id := range []string{"a", "b", "c"} {
		g.Edge("root", id).To.MinSize.X = 1e9
	}
	if _, err := layout.Hierarchical(g, layout.Options{}); err == nil {
		t.Fatal("oversized rank")
	}
}
