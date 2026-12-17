package layout_test

import (
	"testing"

	"github.com/loov/layout"
)

func TestOrientationTurn(t *testing.T) {
	for _, tc := range []struct {
		o        layout.Orientation
		in, want layout.Compass
	}{
		{layout.Upright, layout.West, layout.West},
		{layout.Turned90, layout.West, layout.North},
		{layout.Turned90, layout.NorthEast, layout.SouthEast},
		{layout.Turned180, layout.North, layout.South},
		{layout.Turned270, layout.West, layout.South},
		{layout.Mirrored, layout.West, layout.East},
		{layout.Mirrored | layout.Turned90, layout.West, layout.South},
		{layout.Turned90, layout.CompassAuto, layout.CompassAuto},
	} {
		if got := tc.o.Turn(tc.in); got != tc.want {
			t.Errorf("%v.Turn(%q) = %q, want %q", tc.o, tc.in, got, tc.want)
		}
	}

	if got := (layout.TurnQuarter | layout.TurnMirror).Orientations(); len(got) != 6 || got[0] != layout.Upright {
		t.Errorf("quarter and mirror allow %v", got)
	}
}

// TestTurnTwoPinParts turns two pin parts as a schematic draws them:
// along the line when in series, across it when one end is not drawn,
// hanging from the other
func TestTurnTwoPinParts(t *testing.T) {
	g := layout.NewDigraph()
	g.RankDir = layout.LeftToRight
	g.Splines = layout.SplinesOrtho
	part := func(id string) *layout.Node {
		n := g.Node(id)
		n.Shape = layout.Record
		n.Label = "<p1> |" + id + "|<p2> "
		n.Turns = layout.TurnQuarter | layout.TurnHalf
		return n
	}
	wire := func(from *layout.Node, fromField string, fromSide layout.Compass, to *layout.Node, toField string, toSide layout.Compass) *layout.Edge {
		e := layout.NewEdge(from, to)
		e.FromField, e.FromPort, e.ToField, e.ToPort = fromField, fromSide, toField, toSide
		g.AddEdge(e)
		return e
	}

	in, out := g.Node("in"), g.Node("out")
	// "<p1> |R|<p2> " stacks top to bottom sideways: p1 on the north
	r := part("R")
	c := part("C")
	wire(in, "", layout.CompassAuto, r, "p1", layout.North)
	wire(r, "p2", layout.South, out, "", layout.CompassAuto)
	hang := wire(r, "p2", layout.South, c, "p1", layout.North)

	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}

	rbox, cbox := l.Node(r), l.Node(c)
	if q := rbox.Orientation.Quarters(); q%2 != 1 {
		t.Errorf("R in series is turned %v, want across the stacking, along the line", rbox.Orientation)
	}
	if rbox.Size.X <= rbox.Size.Y {
		t.Errorf("R in series is %v, want wider than tall", rbox.Size)
	}
	if q := cbox.Orientation.Quarters(); q%2 != 0 {
		t.Errorf("C hanging is turned %v, want upright or upside down", cbox.Orientation)
	}
	// the end at the port C hangs from is on its top
	path := l.Edge(hang).Path
	if end := path[len(path)-1]; (end.Y - cbox.Top()).Abs() > 0.01 {
		t.Errorf("C hangs from %v, want its top at %v; turned %v", end, cbox.Top(), cbox.Orientation)
	}
	if diag := layout.Diagnose(l); diag.EdgeThroughNode > 0 || diag.EdgeCrossings > 0 {
		t.Errorf("%v\n%v", diag, diag.Details)
	}
}

// TestTurnTwoPinNet lays a part at the end of a net of two pins along the
// wire to it rather than hanging it, as there is no line to hang across
func TestTurnTwoPinNet(t *testing.T) {
	g := layout.NewDigraph()
	g.RankDir = layout.LeftToRight
	g.Splines = layout.SplinesOrtho
	c := g.Node("c")
	c.Shape, c.Label, c.Turns = layout.Record, "{<p1> |c|<p2> }", layout.TurnQuarter|layout.TurnHalf
	e := layout.NewEdge(g.Node("a"), c)
	e.ToField, e.ToPort, e.Net = "p1", layout.West, "n"
	g.AddEdge(e)
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	box, path := l.Node(c), l.Edge(e).Path
	if len(path) != 2 || box.Size.X <= box.Size.Y {
		t.Errorf("c is %v turned %v with the wire %v, want lying along it", box.Size, box.Orientation, path)
	}
}

func TestTurnInheritedRecord(t *testing.T) {
	for _, variant := range []string{"inherited", "hidden pin", "hidden edge", "missing pin"} {
		g := layout.NewDigraph()
		g.Shape, g.Splines, g.RankDir = layout.Record, layout.SplinesOrtho, layout.LeftToRight
		c := g.Node("C")
		if variant != "inherited" {
			c.Shape = layout.Record
		}
		c.Label = "<p1> |C|<p2> "
		c.Turns = layout.TurnHalf | layout.TurnQuarter
		e := g.Edge("in", "C")
		e.ToField, e.ToPort = "p1", layout.North
		want := layout.Upright
		switch variant {
		case "hidden pin", "hidden edge":
			extra := g.Edge("C", "out")
			extra.Invisible = true
			if variant == "hidden pin" {
				extra.FromField = "p2"
				extra.FromPort = layout.South
			}
		case "missing pin":
			e.ToField = "other"
			want = layout.Turned270
		}
		l, err := layout.Hierarchical(g, layout.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if got := l.Node(c).Orientation; got != want {
			t.Errorf("%s: orientation %v want %v", variant, got, want)
		}
	}
}
