package layout_test

import (
	"fmt"
	"testing"

	"github.com/loov/layout"
)

// TestFieldSides pins the ends at fields to the sides of the node that
// their compass points name, in the drawing's directions whatever the
// RankDir, level with the fields, and routes those that face away from
// their other ends around the node rather than through it
func TestFieldSides(t *testing.T) {
	sides := []layout.Compass{layout.West, layout.East, layout.North, layout.South}
	for _, dir := range []layout.RankDir{layout.TopToBottom, layout.LeftToRight, layout.BottomToTop, layout.RightToLeft} {
		t.Run(string(dir), func(t *testing.T) {
			g := layout.NewDigraph()
			g.RankDir = dir
			g.Splines = layout.SplinesOrtho
			u := g.Node("u")
			u.Shape = layout.Record
			u.Label = "{<a> a|<b> b|<c> c}|u|{<d> d|<e> e|<f> f}"
			var edges []*layout.Edge
			for i, field := range []string{"a", "b", "c", "d", "e", "f"} {
				// into u and out of it, to every side
				e := g.Edge(fmt.Sprint("n", i), "u")
				if i%2 == 1 {
					e = g.Edge("u", fmt.Sprint("n", i))
				}
				e.Directed = false
				if e.From == u {
					e.FromField, e.FromPort = field, sides[i%4]
				} else {
					e.ToField, e.ToPort = field, sides[i%4]
				}
				edges = append(edges, e)
			}

			l, err := layout.Hierarchical(g, layout.Options{})
			if err != nil {
				t.Fatal(err)
			}
			box := l.Node(u)
			for _, e := range edges {
				path := l.Edge(e).Path
				end, next, side := path[0], path[1], e.FromPort
				if e.To == u {
					end, next, side = path[len(path)-1], path[len(path)-2], e.ToPort
				}
				near := func(a, b layout.Length) bool { return (a - b).Abs() < 0.01 }
				var on bool
				out := next.Sub(end)
				switch side {
				case layout.West:
					on = near(end.X, box.Left()) && out.X < 0 && out.Y == 0
				case layout.East:
					on = near(end.X, box.Right()) && out.X > 0 && out.Y == 0
				case layout.North:
					on = near(end.Y, box.Top()) && out.Y < 0 && out.X == 0
				case layout.South:
					on = near(end.Y, box.Bottom()) && out.Y > 0 && out.X == 0
				}
				if !on {
					t.Errorf("%v: end %v leaving to %v is not out of the %v side of %v-%v", e, end, next, side, box.TopLeft(), box.BottomRight())
				}
			}

			diag := layout.Diagnose(l)
			if diag.EdgeThroughNode > 0 || diag.EdgeOverlaps > 0 || diag.NodeOverlaps > 0 {
				t.Errorf("%v\n%v", diag, diag.Details)
			}
		})
	}
}

// TestBackByPort doesn't count an edge as pointing back when it leaves a
// port that faces back, as it goes where the port asks
func TestBackByPort(t *testing.T) {
	g := layout.NewDigraph()
	g.RankDir = layout.LeftToRight
	g.Splines = layout.SplinesOrtho
	u := g.Node("u")
	u.Shape, u.Label = layout.Record, "<in> in|u"
	e := layout.NewEdge(u, g.Node("c"))
	e.FromField, e.FromPort = "in", layout.West
	g.AddEdge(e)
	g.Edge("a", "u") // puts u after a, so c can go before it

	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Node(g.Node("c")).Center.X >= l.Node(u).Center.X {
		t.Skip("c is not before u")
	}
	if diag := layout.Diagnose(l); diag.BackEdges > 0 {
		t.Errorf("%v\n%v", diag, diag.Details)
	}
}

// TestMarginSideways leaves the gap between ranks past the last rank,
// along x when the ranks run sideways, and the gap between nodes below
func TestMarginSideways(t *testing.T) {
	g := layout.NewDigraph()
	g.RankDir = layout.LeftToRight
	g.NodePadding, g.RowPadding = 10, 30
	g.Edge("a", "b")
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if m := l.Margin(); m != (layout.Vector{X: 30, Y: 10}) {
		t.Errorf("margin %v, want {30 10}", m)
	}
}
