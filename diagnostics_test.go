package layout

import (
	"strings"
	"testing"
)

func TestDiagnosticLabelsAndCrossings(t *testing.T) {
	g := NewGraph()
	e := g.Edge("a", "b")
	e.HeadLabel = "head"
	e.TailLabel = "tail"
	f := g.Edge("c", "d")
	e.From.Pos = &Vector{}
	e.To.Pos = &Vector{100, 100}
	f.From.Pos = &Vector{0, 100}
	f.To.Pos = &Vector{100, 0}
	l, err := Hierarchical(g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	l.Edges[0].HeadLabelCenter = l.Node(e.From).Center
	l.Edges[0].TailLabelCenter = Vector{1000, 1000}
	d := Diagnose(l)
	if d.LabelOverlaps == 0 || d.FarLabels == 0 || d.EdgeCrossings != 1 || !strings.Contains(strings.Join(d.Details, " "), "cross at 90") {
		t.Fatalf("%v %v", d, d.Details)
	}
}

func TestThroughSupersedesNear(t *testing.T) {
	g := NewGraph()
	e := g.Edge("a", "b")
	e.From.Pos = &Vector{X: -100}
	e.To.Pos = &Vector{X: 100}
	g.Node("c").Pos = &Vector{}
	for _, p := range []Path{{{-84, 0}, {-18, 0}, {84, 0}}, {{84, 0}, {-18, 0}, {-84, 0}}} {
		e.Pos = p
		l, err := Hierarchical(g, Options{})
		if err != nil {
			t.Fatal(err)
		}
		d := Diagnose(l)
		if d.EdgeThroughNode != 1 || d.EdgeNearNode != 0 {
			t.Fatal(d, d.Details)
		}
	}
}

func TestCrossingTrunk(t *testing.T) {
	g := NewGraph()
	a, b := g.Edge("a", "b"), g.Edge("a", "c")
	a.Net, b.Net = "wire", "wire"
	a.From.Pos = &Vector{}
	a.To.Pos = &Vector{100, 0}
	b.To.Pos = &Vector{100, 100}
	a.Pos = Path{{16, 0}, {84, 0}}
	b.Pos = Path{{16, 0}, {70, 0}, {70, 100}, {84, 100}}
	f := g.Edge("u", "v")
	f.From.Pos = &Vector{50, -50}
	f.To.Pos = &Vector{50, 50}
	l, err := Hierarchical(g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if d := Diagnose(l); d.EdgeCrossings != 1 {
		t.Fatal(d, d.Details)
	}
}

func TestTrialScore(t *testing.T) {
	g := NewGraph()
	g.Splines = SplinesOrtho
	g.Edge("a", "b").Net = "x"
	g.Edge("a", "c").Net = "x"
	l, err := Hierarchical(g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := Diagnose(l)
	l.Wires = nil
	l.Junctions = nil
	if got := trial(l); got.Corners != want.Corners || got.Score() != want.Score() || len(got.Details) != 0 || len(l.Wires) != 0 {
		t.Errorf("%v want score %d and %d corners", got, want.Score(), want.Corners)
	}
}
