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
		{"adc", 7, 110},
		{"pre", 4, 43},
		{"amp", 0, 10},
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
