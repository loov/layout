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
		{"adc", 7, 114},
		{"pre", 4, 48},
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
