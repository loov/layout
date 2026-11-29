package layout_test

import (
	"testing"

	"github.com/loov/layout"
	"github.com/loov/layout/format/dot"
)

// TestStraightenJogs takes the jog out of the wire from OUTB of the
// op-amp in pre to R13, which hangs on it with its label alone
func TestStraightenJogs(t *testing.T) {
	graphs, err := dot.ParseFile("testdata/schematic/pre.gv")
	if err != nil {
		t.Fatal(err)
	}
	g := graphs[0]
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range g.Edges {
		if e.From.ID == "U1" && e.FromField == "p7" && e.To.ID == "R13" {
			if p := l.Edge(e).Path; len(p) != 2 {
				t.Errorf("OUTB to R13 bends: %v", p)
			}
			return
		}
	}
	t.Fatal("no edge from OUTB to R13")
}
