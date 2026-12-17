package graphml

import (
	"bytes"
	"strings"
	"testing"

	"github.com/loov/layout"
)

func TestRoundTrip(t *testing.T) {
	graph := layout.NewDigraph()
	graph.ID = "g"
	graph.Node("A").Label = "Alpha & <Omega>"
	graph.Node("B").Shape = layout.Box
	graph.Edge("A", "B").Label = "a to b"
	graph.Edge("B", "C")

	var buf bytes.Buffer
	if err := Write(&buf, graph); err != nil {
		t.Fatal(err)
	}
	graphs, err := Parse(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if len(graphs) != 1 {
		t.Fatalf("expected one graph, got %d", len(graphs))
	}
	got := graphs[0]
	if got.ID != "g" || !got.Directed || len(got.Nodes) != 3 || len(got.Edges) != 2 {
		t.Fatalf("mismatch: %+v", got)
	}
	if got.Node("A").Label != "Alpha & <Omega>" || got.Node("B").Shape != layout.Box || got.Edges[0].Label != "a to b" {
		t.Errorf("attributes lost: %q %q %q", got.Node("A").Label, got.Node("B").Shape, got.Edges[0].Label)
	}
}

func TestSchemaLocation(t *testing.T) {
	var buf bytes.Buffer
	if err := Write(&buf, layout.NewGraph()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), ` xsi:schemaLocation="`) {
		t.Errorf("missing xsi:schemaLocation:\n%s", &buf)
	}
}

func TestArrowsSetEdgeDirection(t *testing.T) {
	graph := layout.NewGraph()
	forward := graph.Edge("a", "b") // dot's dir=forward in an undirected graph
	forward.ArrowHead, forward.ArrowTail = layout.ArrowNormal, layout.ArrowNone
	graph.Edge("b", "c")
	digraph := layout.NewDigraph()
	none := digraph.Edge("a", "b") // dir=none in a directed graph
	none.ArrowHead, none.ArrowTail = layout.ArrowNone, layout.ArrowNone
	digraph.Edge("b", "c")

	var buf bytes.Buffer
	if err := Write(&buf, graph, digraph); err != nil {
		t.Fatal(err)
	}
	graphs, err := Parse(&buf)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range [][2]bool{{true, false}, {false, true}} {
		edges := graphs[i].Edges
		if edges[0].Directed != want[0] || edges[1].Directed != want[1] {
			t.Errorf("graph %d: edges directed %v, %v, want %v", i, edges[0].Directed, edges[1].Directed, want)
		}
	}
}

func TestNodeDefaultsAndIDs(t *testing.T) {
	g := layout.NewGraph()
	g.Shape = layout.Box
	named := g.Node("_node0")
	named.NoLabel = true
	a, b := &layout.Node{Label: "a\x01"}, &layout.Node{}
	g.AddNode(a)
	g.AddNode(b)
	e := layout.NewEdge(a, b)
	e.Label = "edge\x02"
	g.AddEdge(e)
	var out bytes.Buffer
	if err := Write(&out, g); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "�") {
		t.Fatal("invalid XML label")
	}
	gs, err := Parse(&out)
	if err != nil {
		t.Fatal(err)
	}
	ns := gs[0].Nodes
	edge := gs[0].Edges[0]
	if ns[0].DefaultLabel() != "" || ns[0].Shape != layout.Box || edge.From != ns[1] || edge.To != ns[2] || edge.Label != "edge" || ns[1].Label != "a" || ns[2].DefaultLabel() != "" {
		t.Fatalf("bad round trip %+v", gs[0])
	}
}

func TestPorts(t *testing.T) {
	g := layout.NewGraph()
	e := g.Edge("a", "b")
	e.From.Shape, e.From.Label = layout.Record, "<p> A|<q> B"
	p := layout.Port{Name: "in", Side: layout.North, Offset: 10.25, Stub: 4}
	e.To.Ports = []layout.Port{p}
	e.FromField, e.ToField = "p", "in"
	var buf bytes.Buffer
	if err := Write(&buf, g); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `<port name="p"`) {
		t.Fatal(&buf)
	}
	gs, err := Parse(&buf)
	if err != nil {
		t.Fatal(err)
	}
	got := gs[0].Edges[0]
	if got.FromField != "p" || got.ToField != "in" || len(got.From.Ports) != 0 || len(got.To.Ports) != 1 || got.To.Ports[0] != p {
		t.Fatalf("ports lost on %v", got)
	}
}

func TestPortGeometry(t *testing.T) {
	g := layout.NewGraph()
	e := g.Edge("a", "b")
	e.Net = "x"
	e.FromField = "p"
	e.ToField = "q"
	e.From.MinSize = layout.Vector{X: 120, Y: 120}
	e.From.FixedSize = true
	e.From.Ports = []layout.Port{{Name: "p", Side: layout.East, Offset: 82}}
	e.To.Label = `<<TABLE BORDER="1"><TR><TD PORT="q">A</TD></TR></TABLE>>`
	file := Build(g)
	if len(file.Graphs[0].Node[1].Port) != 1 {
		t.Fatal("missing HTML port")
	}
	var b bytes.Buffer
	if err := Write(&b, g); err != nil {
		t.Fatal(err)
	}
	gs, err := Parse(&b)
	if err != nil {
		t.Fatal(err)
	}
	got := gs[0].Edges[0]
	if got.Net != "x" || got.From.MinSize != e.From.MinSize || !got.From.FixedSize || len(got.To.Ports) != 0 || got.From.Ports[0].Offset != 82 {
		t.Fatal(got)
	}
	for _, body := range []string{`<hyperedge/>`, `<node id="a"><port name="a"/><port name="a"/></node>`} {
		if _, err := ParseString("<graphml><graph>" + body + "</graph></graphml>"); err == nil {
			t.Fatal(body)
		}
	}
}
