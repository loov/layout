package json

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"github.com/loov/layout"
)

func TestRoundTrip(t *testing.T) {
	graph := layout.NewDigraph()
	graph.Edge("A", "B").Label = "x"
	graph.Edge("A", "C")
	l, err := layout.Hierarchical(graph, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := Write(&buf, l); err != nil {
		t.Fatal(err)
	}
	var got Graph
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Nodes) != 3 || len(got.Edges) != 2 || got.Edges[0].LabelPos == nil || len(got.Edges[0].Path) < 2 || got.Width <= 0 {
		t.Fatalf("unexpected output:\n%s", buf.String())
	}
}

func TestNegativePositions(t *testing.T) {
	graph := layout.NewDigraph()
	a, b := graph.Node("a"), graph.Node("b")
	a.Pos, b.Pos = &layout.Vector{X: -100, Y: -50}, &layout.Vector{X: 50, Y: 80}
	a.MinSize, b.MinSize = layout.Vector{X: 20, Y: 20}, layout.Vector{X: 20, Y: 20}
	l, err := layout.Hierarchical(graph, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := Write(&buf, l); err != nil {
		t.Fatal(err)
	}
	var got struct{ X, Y, Width, Height float64 }
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.X > -110 || got.Y > -60 || got.Width <= 0 || got.X+got.Width < 60 || got.Y+got.Height < 90 {
		t.Fatalf("drawing does not contain the nodes:\n%s", buf.String())
	}
}

func TestTurned(t *testing.T) {
	graph := layout.NewDigraph()
	graph.RankDir = layout.LeftToRight
	c := graph.Node("c")
	c.Shape, c.Label, c.Turns = layout.Record, "{<p1> |c|<p2> }", layout.TurnQuarter
	e := graph.Edge("a", "c")
	e.ToField, e.ToPort = "p1", layout.West
	l, err := layout.Hierarchical(graph, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := l.Node(c).Orientation
	if want == layout.Upright {
		t.Fatal("c hanging from p1 is upright")
	}
	if got := Convert(l).Nodes[0].Turned; got != want.String() {
		t.Errorf("turned %q, want %q", got, want)
	}
}

// TestPortsAndWires writes where the ports of a node are and the wire of
// a net, with its junction
func TestPortsAndWires(t *testing.T) {
	graph := layout.NewDigraph()
	graph.Splines = layout.SplinesOrtho
	u := graph.Node("u")
	u.Shape, u.NoLabel, u.FixedSize, u.MinSize = layout.Box, true, true, layout.Vector{X: 40, Y: 40}
	u.Ports = []layout.Port{{Name: "out", Side: layout.South, Offset: 10}, {Name: "vcc", Side: layout.North, Offset: 20, Stub: 10}}
	for _, to := range []string{"a", "b"} {
		e := layout.NewEdge(u, graph.Node(to))
		e.FromField, e.Net = "out", "n1"
		graph.AddEdge(e)
	}
	l, err := layout.Hierarchical(graph, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	out := Convert(l)

	ports := out.Nodes[0].Ports
	box := l.Node(u)
	want := []Port{
		{"out", "s", float64(box.Left() + 10), float64(box.Bottom())},
		{"vcc", "n", float64(box.Left() + 20), float64(box.Top())},
	}
	if !slices.Equal(ports, want) {
		t.Errorf("ports %v, want %v", ports, want)
	}
	if e := out.Edges[0]; e.FromPort != "out" || e.Net != "n1" {
		t.Errorf("edge at %q of net %q", e.FromPort, e.Net)
	}
	if len(out.Wires) != 1 || out.Wires[0].Net != "n1" || len(out.Wires[0].Junctions) != 1 || len(out.Wires[0].Segments) < 3 {
		t.Fatalf("wires %+v", out.Wires)
	}
	// the wire starts at the port
	start := [2]float64{want[0].X, want[0].Y}
	found := false
	for _, s := range out.Wires[0].Segments {
		found = found || [2]float64{s[0], s[1]} == start || [2]float64{s[2], s[3]} == start
	}
	if !found {
		t.Errorf("no segment of %v ends at the port %v", out.Wires[0].Segments, start)
	}
}

func TestDrawnLabelsAndIDs(t *testing.T) {
	g := layout.NewGraph()
	g.Node("_node0")
	a, b := &layout.Node{Label: "a\x01"}, &layout.Node{Label: "hidden", Shape: layout.PointShape}
	g.AddNode(a)
	g.AddNode(b)
	edge := layout.NewEdge(a, b)
	edge.Label = "edge\x02"
	g.AddEdge(edge)
	g.Clusters = []*layout.Cluster{{Nodes: []*layout.Node{b}}}
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	out := Convert(l)
	ns := out.Nodes
	e := out.Edges[0]
	if ns[0].Label != "_node0" || ns[1].Label != "a" || ns[2].Label != "" || e.Label != "edge" || e.From == e.To || e.From == ns[0].ID || e.From != ns[1].ID || e.To != ns[2].ID || out.Clusters[0].Nodes[0] != e.To {
		t.Fatalf("bad export %+v", out)
	}
}

func TestMarkersAndOmittedEdge(t *testing.T) {
	g := layout.NewDigraph()
	e := g.Edge("a", "b")
	e.Net = "x"
	e.ArrowHead, e.ArrowTail = layout.ArrowNone, layout.ArrowDot
	copy := *e
	copy.Label, copy.HeadLabel, copy.TailLabel = "l", "h", "t"
	g.AddEdge(&copy)
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	out := Convert(l)
	if out.Edges[0].ArrowHead != "none" || out.Edges[0].ArrowTail != "dot" {
		t.Fatal(out.Edges)
	}
	if got := out.Edges[1]; len(got.Path) > 0 || got.LabelPos != nil || got.HeadLabelPos != nil || got.TailLabelPos != nil {
		t.Fatalf("suppressed edge has a position %+v", got)
	}
}

func TestAnonymousParent(t *testing.T) {
	g := layout.NewGraph()
	g.Nodes = []*layout.Node{layout.NewNode("x"), layout.NewNode("x")}
	g.Nodes[0].Label = "\u200b<init>"
	g.Nodes[1].Label = "\x10bA\x100"
	g.AddEdge(layout.NewEdge(g.Nodes[0], g.Nodes[1]))
	parent := &layout.Cluster{Nodes: g.Nodes}
	g.Clusters = []*layout.Cluster{parent, {Parent: parent, Nodes: g.Nodes[:1]}}
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	out := Convert(l)
	if out.Clusters[1].Parent == "" || out.Clusters[1].Parent != out.Clusters[0].ID || out.Edges[0].From == out.Edges[0].To || out.Nodes[0].Label != "<init>" || out.Nodes[1].Label != "A" {
		t.Fatal(out)
	}
}
