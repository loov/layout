package dot

import (
	"bytes"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/loov/layout"
)

func TestWritePolylineRoundTrip(t *testing.T) {
	g := layout.NewDigraph()
	e := g.Edge("a", "b")
	e.From.Pos, e.To.Pos = &layout.Vector{X: 50, Y: 50}, &layout.Vector{X: 150, Y: 150}
	e.From.MinSize, e.To.MinSize = layout.Vector{X: 20, Y: 20}, layout.Vector{X: 20, Y: 20}
	e.From.FixedSize, e.To.FixedSize = true, true
	e.Pos = []layout.Vector{{X: 60, Y: 50}, {X: 150, Y: 50}, {X: 150, Y: 140}}
	var out bytes.Buffer
	if err := Write(&out, layoutOf(t, g)); err != nil {
		t.Fatal(err)
	}
	_, edgeAttrs, ok := strings.Cut(out.String(), " -> ")
	if !ok {
		t.Fatal("missing edge")
	}
	_, position, ok := strings.Cut(edgeAttrs, `pos="`)
	if !ok {
		t.Fatal("missing edge position")
	}
	position, _, _ = strings.Cut(position, `"`)
	controls := slices.DeleteFunc(strings.Fields(position), func(field string) bool {
		return strings.HasPrefix(field, "s,") || strings.HasPrefix(field, "e,")
	})
	if got := len(controls); got != 7 {
		t.Fatalf("two segments need seven cubic control points, got %d", got)
	}
	graphs, err := Parse(bytes.NewReader(out.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if got := graphs[0].Edges[0].Pos; !slices.Equal(got, e.Pos) {
		t.Fatalf("path changed: %v, want %v", got, e.Pos)
	}
}

func TestWritePathsAreAcceptedByGraphviz(t *testing.T) {
	neato, err := exec.LookPath("neato")
	if err != nil {
		t.Skip("neato is not installed")
	}
	for _, path := range [][]layout.Vector{
		{{X: 60, Y: 50}, {X: 140, Y: 150}},
		{{X: 60, Y: 50}, {X: 150, Y: 50}, {X: 150, Y: 140}},
	} {
		g := layout.NewDigraph()
		e := g.Edge("a", "b")
		e.From.Pos, e.To.Pos = &layout.Vector{X: 50, Y: 50}, &layout.Vector{X: 150, Y: 150}
		e.From.MinSize, e.To.MinSize = layout.Vector{X: 20, Y: 20}, layout.Vector{X: 20, Y: 20}
		e.From.FixedSize, e.To.FixedSize = true, true
		e.Pos = path
		var out, diagnostics bytes.Buffer
		if err := Write(&out, layoutOf(t, g)); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(neato, "-n2", "-Tsvg")
		cmd.Stdin = &out
		cmd.Stderr = &diagnostics
		if err := cmd.Run(); err != nil {
			t.Fatalf("neato: %v: %s", err, &diagnostics)
		}
		if diagnostics.Len() != 0 {
			t.Fatalf("neato rejected path: %s", &diagnostics)
		}
	}
}

func TestWriteArrowsRoundTripAndRenderInGraphviz(t *testing.T) {
	for _, tc := range []struct {
		name       string
		head, tail layout.Arrow
		directed   bool
		arrows     int
	}{
		{"directed", layout.ArrowDefault, layout.ArrowDefault, true, 1},
		{"undirected", layout.ArrowDefault, layout.ArrowDefault, false, 0},
		{"both", layout.ArrowNormal, layout.ArrowNormal, true, 2},
		{"back", layout.ArrowNone, layout.ArrowNormal, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := layout.NewDigraph()
			e := g.Edge("a", "b")
			e.Directed = tc.directed
			e.ArrowHead = tc.head
			e.ArrowTail = tc.tail
			e.From.Pos, e.To.Pos = &layout.Vector{X: 50, Y: 50}, &layout.Vector{X: 150, Y: 150}
			e.From.MinSize, e.To.MinSize = layout.Vector{X: 20, Y: 20}, layout.Vector{X: 20, Y: 20}
			e.From.FixedSize, e.To.FixedSize = true, true
			e.Pos = []layout.Vector{{X: 60, Y: 50}, {X: 150, Y: 50}, {X: 150, Y: 140}}
			var out bytes.Buffer
			if err := Write(&out, layoutOf(t, g)); err != nil {
				t.Fatal(err)
			}
			graphs, err := Parse(bytes.NewReader(out.Bytes()))
			if err != nil {
				t.Fatal(err)
			}
			if got := graphs[0].Edges[0].Pos; !slices.Equal(got, e.Pos) {
				t.Fatalf("path changed: %v, want %v\n%s", got, e.Pos, &out)
			}

			neato, err := exec.LookPath("neato")
			if err != nil {
				t.Skip("neato is not installed")
			}
			var svg, diagnostics bytes.Buffer
			cmd := exec.Command(neato, "-n2", "-Tsvg")
			cmd.Stdin = &out
			cmd.Stdout = &svg
			cmd.Stderr = &diagnostics
			if err := cmd.Run(); err != nil || diagnostics.Len() != 0 {
				t.Fatalf("neato: %v: %s", err, &diagnostics)
			}
			_, edge, _ := strings.Cut(svg.String(), `class="edge"`)
			if got := strings.Count(edge, "<polygon"); got != tc.arrows {
				t.Fatalf("got %d arrowheads, want %d", got, tc.arrows)
			}
		})
	}
}

func TestWriteQuotesArrowNames(t *testing.T) {
	g := layout.NewDigraph()
	e := g.Edge("a", "b")
	e.ArrowHead, e.ArrowTail = `x]; evil [label="y`, `z]; evil2 [label="w`
	var out bytes.Buffer
	if err := Write(&out, layoutOf(t, g)); err != nil {
		t.Fatal(err)
	}
	graphs, err := Parse(bytes.NewReader(out.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if len(graphs[0].Nodes) != 2 {
		t.Fatalf("arrow names injected nodes:\n%s", &out)
	}
	if got := graphs[0].Edges[0]; got.ArrowHead != e.ArrowHead || got.ArrowTail != e.ArrowTail {
		t.Fatalf("arrows = %q, %q", got.ArrowHead, got.ArrowTail)
	}
}

func TestWriteEscapesRoundTrip(t *testing.T) {
	g := layout.NewDigraph()
	e := g.Edge(`say "hi"`, `back\slash`)
	e.From.Label = "two\nlines"
	e.To.Label = `literal \n and "quotes"`
	e.Label = `C:\dir\"x"`
	var out bytes.Buffer
	if err := Write(&out, layoutOf(t, g)); err != nil {
		t.Fatal(err)
	}
	graphs, err := Parse(bytes.NewReader(out.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	got := graphs[0]
	for i, node := range g.Nodes {
		if got.Nodes[i].ID != node.ID || got.Nodes[i].Label != node.Label {
			t.Errorf("node %q label %q, want %q label %q", got.Nodes[i].ID, got.Nodes[i].Label, node.ID, node.Label)
		}
	}
	if got.Edges[0].Label != e.Label {
		t.Errorf("edge label %q, want %q", got.Edges[0].Label, e.Label)
	}
}

func TestWriteQuotesShape(t *testing.T) {
	g := layout.NewDigraph()
	g.Node("a").Shape = `box]; evil [label="x`
	var out bytes.Buffer
	if err := Write(&out, layoutOf(t, g)); err != nil {
		t.Fatal(err)
	}
	graphs, err := Parse(bytes.NewReader(out.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if len(graphs[0].Nodes) != 1 {
		t.Fatalf("shape injected nodes:\n%s", &out)
	}
}

func TestWriteParseRoundTrip(t *testing.T) {
	g := layout.NewDigraph()
	a, b := g.Node("a"), g.Node("b")
	a.Label = "<<b>bold</b>>"
	a.LineColor = layout.RGB{R: 0xFF}
	a.FillColor = layout.RGBA{G: 0xFF, A: 0x80}
	a.FontColor = layout.RGB{B: 0xFF}
	a.LineStyle = layout.Dashed
	a.LineWidth = 2
	b.Label = "<a>]; evil [label=<x>"
	e := g.Edge("a", "b")
	e.Label = "<<i>e</i>>"
	e.LineColor = layout.RGB{R: 1, G: 2, B: 3}
	e.FontColor = layout.RGB{R: 4}
	e.LineStyle = layout.Dotted
	e.LineWidth = 3
	e.FromPort, e.ToPort = layout.East, layout.North
	outer := &layout.Cluster{ID: "cluster_outer", Label: "<<u>outer</u>>", Nodes: []*layout.Node{a, b}, LineColor: layout.RGB{R: 9}, FillColor: layout.RGB{G: 9}}
	inner := &layout.Cluster{ID: "inner", Label: "in", Nodes: []*layout.Node{b}, Parent: outer}
	g.Clusters = []*layout.Cluster{outer, inner}
	g.Background = layout.RGB{R: 0x12, G: 0x34, B: 0x56}
	var out bytes.Buffer
	if err := Write(&out, layoutOf(t, g)); err != nil {
		t.Fatal(err)
	}
	graphs, err := Parse(bytes.NewReader(out.Bytes()))
	if err != nil {
		t.Fatalf("%v\n%s", err, &out)
	}
	got := graphs[0]
	if len(got.Nodes) != 2 {
		t.Fatalf("got %d nodes\n%s", len(got.Nodes), &out)
	}
	ga := got.Node("a")
	gb := got.Node("b")
	ge := got.Edges[0]
	colors := func(cs ...layout.Color) (s []string) {
		for _, c := range cs {
			s = append(s, rgba(c))
		}
		return s
	}

	for _, tc := range []struct {
		name      string
		got, want any
	}{
		{"background", colors(got.Background), colors(g.Background)},
		{"node label", ga.Label, a.Label},
		{"unbalanced label", strings.TrimPrefix(gb.Label, literalMark), b.Label},
		{"node colors", colors(ga.LineColor, ga.FillColor, ga.FontColor), colors(a.LineColor, a.FillColor, a.FontColor)},
		{"node line", [2]any{ga.LineStyle, ga.LineWidth}, [2]any{a.LineStyle, a.LineWidth}},
		{"edge label", ge.Label, e.Label},
		{"edge colors", colors(ge.LineColor, ge.FontColor), colors(e.LineColor, e.FontColor)},
		{"edge line", [2]any{ge.LineStyle, ge.LineWidth}, [2]any{e.LineStyle, e.LineWidth}},
		{"ports", [2]any{ge.FromPort, ge.ToPort}, [2]any{e.FromPort, e.ToPort}},
		{"clusters", len(got.Clusters), 2},
	} {
		if fmt.Sprint(tc.got) != fmt.Sprint(tc.want) {
			t.Errorf("%s = %v, want %v", tc.name, tc.got, tc.want)
		}
	}

	if len(got.Clusters) == 2 {
		o := got.Clusters[0]
		i := got.Clusters[1]
		if o.Label != outer.Label || rgba(o.LineColor) != rgba(outer.LineColor) || rgba(o.FillColor) != rgba(outer.FillColor) || len(o.Nodes) != 2 {
			t.Errorf("outer cluster = %+v", o)
		}
		if i.Label != "in" || i.Parent != o || len(i.Nodes) != 1 || i.Nodes[0].ID != "b" {
			t.Errorf("inner cluster = %+v", i)
		}
	}
	if t.Failed() {
		t.Log(&out)
	}
}

func rgba(c layout.Color) string {
	if c == nil {
		return "nil"
	}
	return fmt.Sprint(c.RGBA8())
}

func TestWriteBoundsContainNegativePositions(t *testing.T) {
	g := layout.NewDigraph()
	e := g.Edge("a", "b")
	e.From.Pos, e.To.Pos = &layout.Vector{X: -100, Y: -50}, &layout.Vector{X: 50, Y: 80}
	e.From.MinSize, e.To.MinSize = layout.Vector{X: 20, Y: 20}, layout.Vector{X: 20, Y: 20}
	e.From.FixedSize, e.To.FixedSize = true, true
	var out bytes.Buffer
	if err := Write(&out, layoutOf(t, g)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `bb="-110,-60,60,90"`) {
		t.Errorf("bounding box does not contain the nodes:\n%s", &out)
	}
	graphs, err := Parse(bytes.NewReader(out.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	for i, node := range graphs[0].Nodes {
		if *node.Pos != *g.Nodes[i].Pos {
			t.Errorf("%s moved to %v, want %v", node.ID, *node.Pos, *g.Nodes[i].Pos)
		}
	}
}

func TestWriteSeveralGraphs(t *testing.T) {
	a, b := layout.NewDigraph(), layout.NewGraph()
	a.ID, b.ID = "first", "second"
	a.Edge("x", "y")
	b.Edge("y", "z")
	var out bytes.Buffer
	if err := Write(&out, layoutOf(t, a), layoutOf(t, b)); err != nil {
		t.Fatal(err)
	}
	graphs, err := ParseString(out.String())
	if err != nil {
		t.Fatal(err)
	}
	if len(graphs) != 2 || graphs[0].ID != "first" || graphs[1].ID != "second" || graphs[1].Directed {
		t.Fatalf("got %d graphs from:\n%s", len(graphs), out.String())
	}
}

// layoutOf lays out g, keeping the positions and paths it pins
func layoutOf(t *testing.T, g *layout.Graph) *layout.Layout {
	t.Helper()
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestWriteNamedPorts(t *testing.T) {
	g := layout.NewDigraph()
	e := g.Edge("a", "b")
	e.From.Shape, e.From.Label = layout.Record, "<OutPin> output|other"
	e.FromField, e.FromPort = "OutPin", layout.South
	e.To.Ports = []layout.Port{{Name: "InPin", Side: layout.North, Offset: 10, Stub: 5}}
	e.ToField = "InPin"
	var out bytes.Buffer
	if err := Write(&out, layoutOf(t, g)); err != nil {
		t.Fatal(err)
	}
	graphs, err := Parse(&out)
	if err != nil {
		t.Fatal(err)
	}
	got := graphs[0].Edges[0]
	if got.FromField != e.FromField || got.FromPort != e.FromPort || got.ToField != e.ToField || !slices.Equal(got.To.Ports, e.To.Ports) {
		t.Errorf("got %q:%q to %q, ports %v", got.FromField, got.FromPort, got.ToField, got.To.Ports)
	}
}

func TestSuppressedEdgeLabel(t *testing.T) {
	g := layout.NewGraph()
	e := g.Edge("a", "b")
	e.Net = "n"
	copy := *e
	copy.Label, copy.HeadLabel, copy.TailLabel = "l", "h", "t"
	g.AddEdge(&copy)
	var out bytes.Buffer
	if err := Write(&out, layoutOf(t, g)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "lp=") || strings.Count(out.String(), `net="n"`) != 2 {
		t.Fatal(&out)
	}
}

func TestRecordSyntax(t *testing.T) {
	for _, tt := range []struct {
		shape, defaultShape layout.Shape
		label, field        string
	}{
		{layout.Record, layout.Auto, "<f>", "f"},
		{layout.Auto, layout.Record, "<foo>|<default>", "default"},
		{layout.Record, layout.Auto, `<<TABLE><TR><TD PORT="x">x</TD></TR></TABLE>>`, "x"},
	} {
		g := layout.NewGraph()
		g.Shape = tt.defaultShape
		e := g.Edge("a", "b")
		e.From.Shape, e.From.Label, e.FromField = tt.shape, tt.label, tt.field
		var out bytes.Buffer
		if err := Write(&out, layoutOf(t, g)); err != nil {
			t.Fatal(err)
		}
		gs, err := Parse(&out)
		if err != nil {
			t.Fatal(err)
		}
		if got := gs[0].Edges[0]; got.From.Label != tt.label || got.FromField != tt.field || layoutOf(t, gs[0]).Nodes[0].Shape != layout.Record {
			t.Errorf("%q became %q with field %q", tt.label, got.From.Label, got.FromField)
		}
	}
}

func TestWritePortGeometry(t *testing.T) {
	for _, size := range []layout.Vector{{X: 72, Y: 36}, {X: 16, Y: 8}} {
		g := layout.NewDigraph()
		e := g.Edge("a", "b")
		n := e.From
		n.MinSize, n.FixedSize, n.NoLabel = size, true, true
		if size.X == 72 {
			n.Turns = layout.TurnQuarter | layout.TurnHalf
		}
		n.Ports = []layout.Port{{Name: "p", Side: layout.North, Offset: 10, Stub: 5}}
		e.FromField = "p"
		before := layoutOf(t, g).Node(n)
		if n.Turns != 0 && before.Orientation == layout.Upright {
			t.Fatal("expected a turned port")
		}
		var out bytes.Buffer
		if err := Write(&out, layoutOf(t, g)); err != nil {
			t.Fatal(err)
		}
		gs, err := Parse(&out)
		if err != nil {
			t.Fatal(err)
		}
		after := layoutOf(t, gs[0]).Nodes[0]
		if before.Size != after.Size || !slices.Equal(before.Ports, after.Ports) {
			t.Errorf("before %v after %v", before, after)
		}
	}
}

func TestCustomPortNames(t *testing.T) {
	g := layout.NewDigraph()
	a := g.Node("a")
	a.Shape = layout.Box
	for i, name := range []string{"x:y", "x,y", " x ", `"a"`, "p:w:0,q", "n", "x%+y"} {
		a.Ports = append(a.Ports, layout.Port{Name: name, Side: layout.East, Offset: 10})
		g.Edge("a", fmt.Sprint(i)).FromField = name
	}
	g.Edge("a", "compass").FromPort = layout.North
	var out bytes.Buffer
	if err := Write(&out, layoutOf(t, g)); err != nil {
		t.Fatal(err)
	}
	gs, err := ParseString(out.String())
	if err != nil {
		t.Fatal(err)
	}
	if got := gs[0].Nodes[0].Ports; !slices.Equal(got, a.Ports) {
		t.Fatalf("ports %v want %v", got, a.Ports)
	}
	for i, want := range g.Edges {
		if got := gs[0].Edges[i]; got.FromField != want.FromField || got.FromPort != want.FromPort {
			t.Errorf("%q:%q became %q:%q", want.FromField, want.FromPort, got.FromField, got.FromPort)
		}
	}
	if _, err := exec.LookPath("neato"); err == nil {
		cmd := exec.Command("neato", "-n2", "-Tsvg")
		cmd.Stdin = &out
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil || strings.Contains(stderr.String(), "unrecognized") {
			t.Fatalf("neato %v %s", err, &stderr)
		}
	}
}

func TestExportIdentities(t *testing.T) {
	g := layout.NewGraph()
	a, b := layout.NewNode(""), layout.NewNode("")
	g.Nodes = []*layout.Node{a, b, layout.NewNode("x"), layout.NewNode("x")}
	g.AddEdge(layout.NewEdge(a, b))
	g.Clusters = []*layout.Cluster{{ID: "x", Nodes: g.Nodes[:2]}, {ID: "cluster_x", Nodes: g.Nodes[2:]}}
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Write(&out, l); err != nil {
		t.Fatal(err)
	}
	gs, err := Parse(&out)
	if err != nil {
		t.Fatal(err)
	}
	h := gs[0]
	if len(h.Nodes) != 4 || len(h.Clusters) != 2 || h.Edges[0].From == h.Edges[0].To || h.Nodes[0].DefaultLabel() != "" || h.Nodes[3].DefaultLabel() != "x" {
		t.Fatal(h)
	}
}

func TestInheritedFillAndEndEscapes(t *testing.T) {
	gs, err := ParseString(`digraph {node [style=filled,color=red];a [color=blue];b [style=solid];a -> b [headlabel="\T",taillabel="\H"]}`)
	if err != nil {
		t.Fatal(err)
	}
	e := gs[0].Edges[0]
	if e.From.FillColor == nil || rgba(e.From.FillColor) != rgba(e.From.LineColor) || e.To.FillColor != nil || e.HeadLabel != "a" || e.TailLabel != "b" {
		t.Fatalf("%v %v %q %q", e.From.FillColor, e.To.FillColor, e.HeadLabel, e.TailLabel)
	}
}

func TestPinnedDrawingRoundTrip(t *testing.T) {
	gs, err := ParseString(`graph {a [shape=record,label="<p> AAA|<q> BBB",turns=all]; a:p:n -- b [headlabel=H,taillabel=T,minlen=2]; b [peripheries=2,tooltip=test]}`)
	if err != nil {
		t.Fatal(err)
	}
	before := layoutOf(t, gs[0])
	var buf bytes.Buffer
	if err := Write(&buf, before); err != nil {
		t.Fatal(err)
	}
	gs, err = Parse(&buf)
	if err != nil {
		t.Fatal(err)
	}
	after := layoutOf(t, gs[0])
	if before.Nodes[0].Orientation == layout.Upright || before.Nodes[0].Orientation != after.Nodes[0].Orientation || before.Nodes[1].Size != after.Nodes[1].Size || gs[0].Nodes[1].Tooltip != "test" || gs[0].Edges[0].MinLen != 2 {
		t.Fatalf("%v -> %v", before.Nodes, after.Nodes)
	}
	a, b := before.Edges[0], after.Edges[0]
	if a.HeadLabelCenter.Sub(b.HeadLabelCenter).Len() > 1e-6 || a.TailLabelCenter.Sub(b.TailLabelCenter).Len() > 1e-6 {
		t.Fatalf("%v -> %v", a, b)
	}
}
