package layout_test

import (
	"testing"

	"github.com/loov/layout"
	"github.com/loov/layout/format/dot"
)

// TestFeedbackBeside keeps the feedback loop of an amplifier beside it, on
// its rank, rather than ranks past it, on the side of the pins it leads
// between, with the edges around the amplifier rather than through it
func TestFeedbackBeside(t *testing.T) {
	g, u, rf, load := feedbackAmp(true)
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ubox, rbox := l.Node(u), l.Node(rf)
	if (ubox.Center.X - rbox.Center.X).Abs() > 0.01 {
		t.Errorf("Rf at %v is off the rank of U at %v", rbox.Center, ubox.Center)
	}
	if rbox.Bottom() > ubox.Top() {
		t.Errorf("Rf %v-%v is not above U %v-%v, by fb at the top of U", rbox.TopLeft(), rbox.BottomRight(), ubox.TopLeft(), ubox.BottomRight())
	}
	if l.Node(load).Center.X <= ubox.Right() {
		t.Errorf("the load at %v is not past U", l.Node(load).Center)
	}
	if diag := layout.Diagnose(l); diag.EdgeThroughNode > 0 || diag.EdgeCrossings > 0 || diag.EdgeOverlaps > 0 {
		t.Errorf("%v\n%v", diag, diag.Details)
	}
}

// TestFeedbackNeedsNets leaves the feedback loop ranks past the amplifier
// when its edges are not nets: a loop beside a node reads well only as
// wires
func TestFeedbackNeedsNets(t *testing.T) {
	g, u, rf, _ := feedbackAmp(false)
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Node(rf).Center.X <= l.Node(u).Right() {
		t.Errorf("Rf at %v is not past U at %v", l.Node(rf).Center, l.Node(u).Center)
	}
}

// feedbackAmp returns an inverting amplifier U with its feedback resistor
// Rf and its load L, with the edges as nets when nets is set
func feedbackAmp(nets bool) (g *layout.Graph, u, rf, load *layout.Node) {
	g = layout.NewDigraph()
	g.RankDir = layout.LeftToRight
	g.Splines = layout.SplinesOrtho
	part := func(id, label string) *layout.Node {
		n := g.Node(id)
		n.Shape, n.Label = layout.Record, label
		return n
	}
	wire := func(from *layout.Node, fromField string, fromSide layout.Compass, to *layout.Node, toField string, toSide layout.Compass) {
		e := layout.NewEdge(from, to)
		e.FromField, e.FromPort, e.ToField, e.ToPort = fromField, fromSide, toField, toSide
		if nets {
			e.Net = from.ID + ":" + fromField
		}
		g.AddEdge(e)
	}

	u = part("U", "{{<fb> fb|<in> in}|U|{<out> out}}")
	rf = part("Rf", "{<p1> |Rf|<p2> }")
	rin := part("Rin", "{<p1> |Rin|<p2> }")
	load = part("L", "{<p1> |L|<p2> }")
	src := g.Node("src")
	wire(src, "", layout.CompassAuto, rin, "p1", layout.West)
	wire(rin, "p2", layout.East, u, "in", layout.West)
	wire(u, "out", layout.East, rf, "p2", layout.East)
	wire(rf, "p1", layout.West, u, "fb", layout.West)
	wire(u, "out", layout.East, load, "p1", layout.West)
	return g, u, rf, load
}

// TestFeedbackOrder puts the parts of the loop of the second op-amp in
// pre that lead to the output of the first, R11, past those that lead to
// its own, C6 and R12, here kept upright, along the rank, on the side its
// wires pass fewer pins to, so that the wire of the other output runs
// around them rather than across
func TestFeedbackOrder(t *testing.T) {
	graphs, err := dot.ParseFile("testdata/schematic/pre.gv")
	if err != nil {
		t.Fatal(err)
	}
	g := graphs[0]
	g.NodeByID["C6"].Turns, g.NodeByID["R12"].Turns = 0, 0
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	u := l.Node(g.NodeByID["U1"])
	r11 := l.Node(g.NodeByID["R11"])
	if r11.Top() < u.Bottom() {
		t.Fatalf("R11 at %v is not below U1 at %v", r11.Center, u.Center)
	}
	for _, id := range []string{"C6", "R12"} {
		if b := l.Node(g.NodeByID[id]); b.Center.Y >= r11.Center.Y {
			t.Errorf("%s at %v is past R11 at %v", id, b.Center, r11.Center)
		}
	}
}
