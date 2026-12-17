package layout_test

import (
	"bytes"
	"math"
	"path/filepath"
	"slices"
	"testing"

	"github.com/loov/layout"
	"github.com/loov/layout/format/dot"
)

// TestPinned round-trips a layout through dot: positions written by
// dot.Write are read back as pos and kept by Hierarchical.
func TestPinned(t *testing.T) {
	graphs, err := dot.ParseFile(filepath.Join("testdata", "graphviz", "fsm.gv"))
	if err != nil {
		t.Fatal(err)
	}
	graph := graphs[0]
	l, err := layout.Hierarchical(graph, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := dot.Write(&out, l); err != nil {
		t.Fatal(err)
	}
	parsed, err := dot.Parse(bytes.NewReader(out.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	pinned := parsed[0]
	for _, node := range pinned.Nodes {
		if node.Pos == nil {
			t.Fatalf("expected node %v to be pinned", node)
		}
	}
	again, err := layout.Hierarchical(pinned, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	near := func(a, b layout.Vector) bool {
		return math.Abs(float64(a.X-b.X)) < 0.05 && math.Abs(float64(a.Y-b.Y)) < 0.05
	}
	for i, node := range graph.Nodes {
		want, got := l.Nodes[i].Center, again.Node(pinned.NodeByID[node.ID]).Center
		if !near(got, want) {
			t.Errorf("node %v moved from %v to %v", node.ID, want, got)
		}
	}

	for i, edge := range graph.Edges {
		want, got := l.Edges[i], again.Edges[i]
		if len(got.Path) != len(want.Path) || !near(got.Path[0], want.Path[0]) || !near(got.Path[len(got.Path)-1], want.Path[len(want.Path)-1]) {
			t.Errorf("edge %v path changed: %v -> %v", edge, want.Path, got.Path)
		}
		if edge.Label != "" && !near(got.LabelCenter, want.LabelCenter) {
			t.Errorf("edge %v label moved from %v to %v", edge, want.LabelCenter, got.LabelCenter)
		}
	}
}

func TestPinnedNamedPortsAndOrigin(t *testing.T) {
	g := layout.NewDigraph()
	e := g.Edge("a", "b")
	e.From.Pos, e.To.Pos = &layout.Vector{100, 100}, &layout.Vector{300, 100}
	for _, n := range g.Nodes {
		n.Shape, n.FixedSize, n.MinSize = layout.Box, true, layout.Vector{100, 100}
		n.Ports = []layout.Port{{Name: "in", Side: layout.West, Offset: 10}, {Name: "out", Side: layout.East, Offset: 10}}
	}
	e.FromField, e.ToField = "out", "in"
	e.Label, e.LabelPos = "origin", &layout.Vector{}
	for name, run := range algorithms {
		e.Pos = nil
		l, err := run(g)
		if err != nil {
			t.Fatal(err)
		}
		p := l.Edge(e)
		if p.LabelCenter != *e.LabelPos || len(l.Node(e.From).Ports) != 2 || len(p.Path) != 2 || p.Path[0] != (layout.Vector{150, 60}) || p.Path[1] != (layout.Vector{250, 60}) {
			t.Errorf("%s: unexpected ports or label position %v, %v", name, l.Nodes, p)
		}
		e.Pos = layout.Path{{150, 80}, {250, 80}}
		l, err = run(g)
		if err != nil {
			t.Fatal(err)
		}
		if got := l.Edge(e).Path; !slices.Equal(got, e.Pos) {
			t.Errorf("%s moved given path to %v", name, got)
		}
	}
}

func TestPinnedPortFacesAway(t *testing.T) {
	for name, run := range algorithms {
		g := layout.NewGraph()
		e := g.Edge("a", "b")
		e.From.Pos, e.To.Pos = &layout.Vector{100, 100}, &layout.Vector{300, 100}
		for _, n := range g.Nodes {
			n.Shape, n.FixedSize, n.MinSize = layout.Box, true, layout.Vector{100, 100}
			n.Ports = []layout.Port{{Name: "left", Side: layout.West, Offset: 10}, {Name: "right", Side: layout.East, Offset: 10}}
		}
		e.FromField, e.ToField = "left", "right"
		l, err := run(g)
		if err != nil {
			t.Fatal(err)
		}
		path := l.Edge(e).Path
		if path[1].X >= 50 || path[len(path)-2].X <= 350 {
			t.Errorf("%s: wrong approach in %v", name, path)
		}
		for a, b := range path.Segments() {
			for _, box := range l.Nodes {
				for i := 1; i < 100; i++ {
					p := a.Add(b.Sub(a).Scale(layout.Length(i) / 100))
					if p.X > box.Left() && p.X < box.Right() && p.Y > box.Top() && p.Y < box.Bottom() {
						t.Fatalf("%s: %v crosses %v", name, path, box)
					}
				}
			}
		}
	}
}
