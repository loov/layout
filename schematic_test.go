package layout_test

import (
	"path/filepath"
	"testing"

	"github.com/loov/layout"
	"github.com/loov/layout/format/dot"
)

// TestSchematics lays out the schematics in testdata/schematic, which use
// port sides, turning parts, nets and feedback loops together, and parts
// with ports at exact spots and stubs in amp, compares
// them to the .svg next to them, and keeps their diagnostics from getting
// worse than when the features landed, and their junctions out from under
// arrowheads
func TestSchematics(t *testing.T) {
	for _, tc := range []struct {
		name      string
		crossings int
		score     int
	}{
		{"adc", 2, 52},
		{"pre", 4, 42},
		{"amp", 0, 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join("testdata", "schematic", tc.name+".gv")
			graphs, err := dot.ParseFile(file)
			if err != nil {
				t.Fatal(err)
			}
			graph := graphs[0]
			checkGolden(t, filepath.Join("testdata", "schematic", tc.name+".svg"), graph, layout.Options{})

			l, err := layout.Hierarchical(graph, layout.Options{})
			if err != nil {
				t.Fatal(err)
			}
			diag := layout.Diagnose(l)
			if diag.EdgeThroughNode > 0 || diag.NodeOverlaps > 0 || diag.EdgeCrossings > tc.crossings || diag.Score() > tc.score {
				t.Errorf("got %v; want no edges through or overlapping nodes, crossings <= %d, score <= %d", diag, tc.crossings, tc.score)
			}
			for i, edge := range graph.Edges {
				path := l.Edges[i].Path
				for a, b := range path.Segments() {
					if a.X != b.X && a.Y != b.Y {
						t.Errorf("%v runs diagonally from %v to %v", edge, a, b)
					}
				}
				if len(path) >= 2 {
					for _, end := range []struct {
						node *layout.Node
						at   layout.Vector
					}{{edge.From, path[0]}, {edge.To, path[len(path)-1]}} {
						box := l.Node(end.node)
						tl, br := box.TopLeft(), box.BottomRight()
						if end.at.X < tl.X-1 || end.at.X > br.X+1 || end.at.Y < tl.Y-1 || end.at.Y > br.Y+1 {
							t.Errorf("%v ends at %v, off %s at %v-%v", edge, end.at, end.node.ID, tl, br)
						}
					}
				}
				if !edge.HeadMarker().Drawn() || len(path) == 0 {
					continue
				}
				for _, j := range l.Junctions {
					if d := j.Sub(path[len(path)-1]).Len(); d < 2*l.Graph.EdgePadding {
						t.Errorf("junction %v is %v from the arrowhead of %v", j, d, edge)
					}
				}
			}
		})
	}
}

// TestFreeRanks lets the nodes of pre leave the lines of their ranks,
// which shortens its wires, with nothing overlapping, no more crossings,
// and no edge turned back against the ranks; with nets, as pre has, that
// is the default, see RanksAuto
func TestFreeRanks(t *testing.T) {
	graphs, err := dot.ParseFile(filepath.Join("testdata", "schematic", "pre.gv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := func(ranks layout.Ranks) (int, layout.Diagnostics) {
		l, err := layout.Hierarchical(graphs[0], layout.Options{Ranks: ranks})
		if err != nil {
			t.Fatal(err)
		}
		xs := map[layout.Length]bool{}
		for _, n := range l.Nodes {
			xs[n.Center.X] = true
		}
		return len(xs), layout.Diagnose(l)
	}
	tied, tdiag := lines(layout.RanksTied)
	free, fdiag := lines(layout.RanksFree)
	if auto, adiag := lines(layout.RanksAuto); auto != free || adiag.String() != fdiag.String() {
		t.Errorf("auto %v\nfree %v", adiag, fdiag)
	}
	if free <= tied {
		t.Errorf("nodes are in %d columns free, %d tied; want more free", free, tied)
	}
	if fdiag.NodeOverlaps > 0 || fdiag.EdgeThroughNode > 0 || fdiag.EdgeCrossings > tdiag.EdgeCrossings || fdiag.EdgeLength >= tdiag.EdgeLength ||
		fdiag.BackEdges > 0 || fdiag.Score() > tdiag.Score() {
		t.Errorf("free %v\ntied %v", fdiag, tdiag)
	}
}

// TestHangBefore hangs the pull-ups of adc, R21 and R18, below the wires
// from the labels of SDA and SCL to the pins of U2, before U2, rather than
// past the wires that leave U2 there to C13 and C16, and not off the
// labels themselves
func TestHangBefore(t *testing.T) {
	graphs, err := dot.ParseFile(filepath.Join("testdata", "schematic", "adc.gv"))
	if err != nil {
		t.Fatal(err)
	}
	g := graphs[0]
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	u := l.Node(g.NodeByID["U2"])
	for _, pair := range [][2]string{{"x_SDA", "R21"}, {"x_SCL", "R18"}} {
		label, part := l.Node(g.NodeByID[pair[0]]), l.Node(g.NodeByID[pair[1]])
		if part.Right() >= u.Left() || part.Top() < label.Bottom() {
			t.Errorf("%s at %v is not below %s at %v, before U2 at %v", pair[1], part.Center, pair[0], label.Center, u.Center)
		}
	}
	// AM and AP take turns along U2, which crosses their wires
	if d := layout.Diagnose(l); d.EdgeCrossings > 2 || d.SplitEnds > 0 {
		t.Errorf("%v\n%v", d, d.Details)
	}
}

// TestHangLadder hangs the decoupling caps of adc, which stack in a
// column beside U2, to the side of the wire that runs down past them,
// as rungs of a ladder, rather than below it with a jog to each
func TestHangLadder(t *testing.T) {
	graphs, err := dot.ParseFile(filepath.Join("testdata", "schematic", "adc.gv"))
	if err != nil {
		t.Fatal(err)
	}
	g := graphs[0]
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"C15", "C17", "C13", "C16", "C14", "C28", "C12", "C27"} {
		if box := l.Node(g.NodeByID[id]); box.Size.X <= box.Size.Y {
			t.Errorf("%s is %v turned %v, want lying across the wire", id, box.Size, box.Orientation)
		}
	}
}
