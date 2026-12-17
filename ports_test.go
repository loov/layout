package layout_test

import (
	"math"
	"testing"

	"github.com/loov/layout"
)

func TestHierarchicalCompassPortsKeepPhysicalDirections(t *testing.T) {
	for _, dir := range []layout.RankDir{layout.TopToBottom, layout.LeftToRight, layout.BottomToTop, layout.RightToLeft} {
		for _, port := range []layout.Compass{layout.North, layout.NorthEast, layout.East, layout.SouthEast, layout.South, layout.SouthWest, layout.West, layout.NorthWest, layout.Center} {
			t.Run(string(dir)+"/"+string(port), func(t *testing.T) {
				g := layout.NewDigraph()
				g.RankDir = dir
				e := g.Edge("a", "b")
				e.From.MinSize = layout.Vector{X: 60, Y: 30}
				e.To.MinSize = layout.Vector{X: 40, Y: 20}
				e.FromPort, e.ToPort = port, port
				for range 2 {
					l, err := layout.Hierarchical(g, layout.Options{})
					if err != nil {
						t.Fatal(err)
					}
					assertPortEndpoints(t, l, e)
					if e.FromPort != port || e.ToPort != port {
						t.Fatal("layout changed port attributes")
					}
				}
			})
		}
	}
}

func assertPortEndpoints(t *testing.T, l *layout.Layout, e *layout.Edge) {
	t.Helper()
	path := l.Edge(e).Path
	if len(path) < 2 {
		t.Fatalf("missing path: %v", path)
	}
	for _, end := range []struct{ got, want layout.Vector }{
		{path[0], l.Node(e.From).CompassPoint(e.FromPort)},
		{path[len(path)-1], l.Node(e.To).CompassPoint(e.ToPort)},
	} {
		if math.Hypot(float64(end.got.X-end.want.X), float64(end.got.Y-end.want.Y)) > 1e-6 {
			t.Errorf("endpoint = %v, want %v", end.got, end.want)
		}
	}
}

func TestHierarchicalRestoresPortsOfRepeatedEdge(t *testing.T) {
	g := layout.NewDigraph()
	g.RankDir = layout.LeftToRight
	e := g.Edge("a", "b")
	g.Edges = append(g.Edges, e)
	e.FromPort = layout.East
	if _, err := layout.Hierarchical(g, layout.Options{}); err != nil {
		t.Fatal(err)
	}
	if e.FromPort != layout.East {
		t.Fatalf("FromPort = %q, want %q", e.FromPort, layout.East)
	}
}

func TestStraightLineRoutingPreservesExplicitPorts(t *testing.T) {
	for _, dir := range []layout.RankDir{layout.TopToBottom, layout.LeftToRight, layout.BottomToTop, layout.RightToLeft} {
		t.Run(string(dir), func(t *testing.T) {
			g := layout.NewDigraph()
			g.RankDir = dir
			g.Splines = layout.SplinesLine
			e := g.Edge("a", "b")
			e.MinLen = 2
			e.FromPort = layout.West
			e.ToPort = layout.East
			l, err := layout.Hierarchical(g, layout.Options{})
			if err != nil {
				t.Fatal(err)
			}
			if n := len(l.Edge(e).Path); n != 2 {
				t.Fatalf("straight path has %d points", n)
			}
			assertPortEndpoints(t, l, e)
		})
	}
}

func TestPinnedLayoutsHonorPorts(t *testing.T) {
	for name, run := range algorithms {
		t.Run(name, func(t *testing.T) {
			g := layout.NewDigraph()
			e := g.Edge("a", "b")
			e.From.Pos, e.To.Pos = &layout.Vector{X: 100, Y: 100}, &layout.Vector{X: 100, Y: 200}
			e.FromPort, e.ToPort = layout.East, layout.West
			l, err := run(g)
			if err != nil {
				t.Fatal(err)
			}
			assertPortEndpoints(t, l, e)
		})
	}
}

func TestSelfLoopsHonorPortsAndAvoidTheNode(t *testing.T) {
	for _, splines := range []layout.Splines{"", layout.SplinesOrtho} {
		testLoopPorts(t, splines)
	}
}

func testLoopPorts(t *testing.T, splines layout.Splines) {
	t.Helper()
	ports := []layout.Compass{layout.CompassAuto, layout.North, layout.NorthEast, layout.East, layout.SouthEast, layout.South, layout.SouthWest, layout.West, layout.NorthWest}
	for _, dir := range []layout.RankDir{layout.TopToBottom, layout.LeftToRight, layout.BottomToTop, layout.RightToLeft, "pinned"} {
		for _, from := range ports {
			for _, to := range ports {
				g := layout.NewDigraph()
				g.Splines = splines
				e := g.Edge("a", "a")
				e.From.Shape = layout.Box
				e.FromPort, e.ToPort = from, to
				if dir == "pinned" {
					e.From.Pos = &layout.Vector{X: 100, Y: 100}
				} else {
					g.RankDir = dir
				}
				l, err := layout.Hierarchical(g, layout.Options{})
				if err != nil {
					t.Fatal(err)
				}
				name := string(dir) + "/" + string(from) + "-" + string(to)
				n := l.Node(e.From)
				path := l.Edge(e).Path
				if want := n.CompassPoint(from); from != layout.CompassAuto && path[0] != want {
					t.Errorf("%s: start %v, want %v", name, path[0], want)
				}
				if want := n.CompassPoint(to); to != layout.CompassAuto && path[len(path)-1] != want {
					t.Errorf("%s: end %v, want %v", name, path[len(path)-1], want)
				}
				for i := 0; i+1 < len(path); i++ {
					if splines == layout.SplinesOrtho && path[i].X != path[i+1].X && path[i].Y != path[i+1].Y {
						t.Errorf("%s: diagonal segment %d in %v", name, i, path)
					}
					for k := 1; k < 20; k++ {
						f := layout.Length(k) / 20
						d := path[i+1].Sub(path[i])
						p := path[i].Add(layout.Vector{X: d.X * f, Y: d.Y * f})
						if p.X > n.Left()+0.01 && p.X < n.Right()-0.01 && p.Y > n.Top()+0.01 && p.Y < n.Bottom()-0.01 {
							t.Errorf("%s: segment %d passes through the node at %v: %v", name, i, p, path)
							break
						}
					}
				}
			}
		}
	}
}

func TestSelfLoopLabelFollowsPortedLoop(t *testing.T) {
	g := layout.NewDigraph()
	e := g.Edge("a", "a")
	e.Label = "loop"
	e.FromPort, e.ToPort = layout.NorthWest, layout.SouthWest
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	path := l.Edge(e)
	node := l.Node(e.From)
	if path.LabelCenter.X+path.LabelSize.X/2 > node.Left() {
		t.Fatalf("label at %v is not left of the node at %v", path.LabelCenter, node.Center)
	}
}

func TestFlatEdgeOnePort(t *testing.T) {
	for _, start := range []bool{true, false} {
		g := layout.NewDigraph()
		g.Splines, g.Shape = layout.SplinesOrtho, layout.Box
		e := g.Edge("a", "b")
		g.SameRank = [][]*layout.Node{g.Nodes}
		if start {
			e.FromPort = layout.North
		} else {
			e.ToPort = layout.North
		}
		l, err := layout.Hierarchical(g, layout.Options{})
		if err != nil {
			t.Fatal(err)
		}
		p := l.Edge(e).Path
		at, next, node := p[0], p[1], e.From
		if !start {
			at, next, node = p[len(p)-1], p[len(p)-2], e.To
		}
		if at != l.Node(node).CompassPoint(layout.North) || next.Y >= at.Y || next.X != at.X {
			t.Errorf("north end on %v points the wrong way in %v", node, p)
		}
		if d := layout.Diagnose(l); d.EdgeThroughNode != 0 || d.Shafts != 0 {
			t.Errorf("%v: %v", l.Edge(e).Path, d.Details)
		}
	}
}

func TestParallelPortWeights(t *testing.T) {
	g := layout.NewDigraph()
	a, b := g.Node("a"), g.Node("b")
	for i, side := range []layout.Compass{layout.East, layout.West} {
		e := layout.NewEdge(a, b)
		e.FromPort, e.Weight = side, []float64{1, 100}[i]
		g.AddEdge(e)
	}
	g.Edge("b", "c").Weight = 50
	g.Edge("a", "c").MinLen = 4
	for range 2 {
		l, err := layout.Hierarchical(g, layout.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if l.Node(b).Center.Y-l.Node(a).Center.Y >= l.Node(g.Node("c")).Center.Y-l.Node(b).Center.Y {
			t.Error("combined weight should keep b closer to a")
		}
		g.Edges[0], g.Edges[1] = g.Edges[1], g.Edges[0]
	}
}

func TestNamedPortLoop(t *testing.T) {
	g := layout.NewGraph()
	g.Splines = layout.SplinesOrtho
	n := g.Node("a")
	n.Shape, n.FixedSize, n.MinSize = layout.Box, true, layout.Vector{100, 100}
	n.Ports = []layout.Port{{Name: "p", Side: layout.East, Offset: 10}, {Name: "q", Side: layout.East, Offset: 45}}
	e := g.Edge("a", "a")
	e.FromField, e.ToField = "p", "q"
	for name, run := range algorithms {
		l, err := run(g)
		if err != nil {
			t.Fatal(err)
		}
		ports, path := l.Node(n).Ports, l.Edge(e).Path
		if len(ports) != 2 || len(path) < 4 || path[0] != ports[0].Pos || path[len(path)-1] != ports[1].Pos {
			t.Fatalf("%s: path %v, ports %v", name, path, ports)
		}
		for a, b := range path.Segments() {
			if a.X != b.X && a.Y != b.Y {
				t.Errorf("%s: diagonal in %v", name, path)
			}
		}
	}
}

func TestFlatSouthAvoidsMiddleNode(t *testing.T) {
	for _, to := range []layout.Compass{layout.CompassAuto, layout.North} {
		g := layout.NewDigraph()
		g.Splines, g.Shape = layout.SplinesOrtho, layout.Box
		g.Edge("a", "b")
		g.Edge("b", "c")
		e := g.Edge("a", "c")
		e.FromPort, e.ToPort = layout.South, to
		g.SameRank = [][]*layout.Node{g.Nodes}
		l, err := layout.Hierarchical(g, layout.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if d := layout.Diagnose(l); d.EdgeThroughNode != 0 {
			t.Errorf("%v: %v", l.Edge(e).Path, d.Details)
		}
	}
}

func TestFlatSidePortLanes(t *testing.T) {
	for _, side := range []layout.Compass{layout.East, layout.West, layout.North, layout.South} {
		g := layout.NewDigraph()
		g.Splines, g.Shape = layout.SplinesOrtho, layout.Box
		e := g.Edge("a", "b")
		n := e.From
		n.FixedSize, n.MinSize = true, layout.Vector{100, 100}
		n.Ports = []layout.Port{{Name: "p", Side: side, Offset: 10}, {Name: "q", Side: side, Offset: 80}}
		f := layout.NewEdge(n, e.To)
		g.AddEdge(f)
		e.FromField, f.FromField = "q", "p"
		g.SameRank = [][]*layout.Node{g.Nodes}
		l, err := layout.Hierarchical(g, layout.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if d := layout.Diagnose(l); d.EdgeOverlaps != 0 || d.EdgeCrossings != 0 {
			t.Errorf("%s: %v %v %v", side, l.Edge(e).Path, l.Edge(f).Path, d.Details)
		}
	}
}

func TestRecordLoopFields(t *testing.T) {
	for _, pinned := range []bool{false, true} {
		g := layout.NewGraph()
		g.Splines = layout.SplinesOrtho
		n := g.Node("a")
		n.Shape, n.Label, n.FixedSize, n.MinSize = layout.Record, "<p>A|<q>B", true, layout.Vector{100, 100}
		if pinned {
			n.Pos = &layout.Vector{100, 100}
		}
		e := g.Edge("a", "a")
		e.FromField, e.ToField, e.ToPort = "p", "q", layout.North
		for name, run := range algorithms {
			l, err := run(g)
			if err != nil {
				t.Fatal(err)
			}
			p, b := l.Edge(e).Path, l.Node(n)
			if p[0] != (layout.Vector{b.Center.X - 25, b.Top()}) || p[len(p)-1] != (layout.Vector{b.Center.X + 25, b.Top()}) {
				t.Errorf("%s: wrong record attachments on %v at %v", name, p, b)
			}
		}
	}
}

func TestPinnedRecordFields(t *testing.T) {
	for _, dir := range []layout.RankDir{layout.TopToBottom, layout.LeftToRight} {
		g := layout.NewGraph()
		g.RankDir = dir
		e := g.Edge("a", "b")
		e.FromField = "p"
		n := e.From
		n.Shape, n.Label, n.FixedSize, n.MinSize = layout.Record, "<p>A|<q>B", true, layout.Vector{100, 100}
		n.Pos, e.To.Pos = &layout.Vector{100, 100}, &layout.Vector{100, 300}
		want := layout.Vector{75, 150}
		if dir.Sideways() {
			e.To.Pos = &layout.Vector{300, 100}
			want = layout.Vector{150, 75}
		}
		for name, run := range algorithms {
			l, err := run(g)
			if err != nil {
				t.Fatal(err)
			}
			if got := l.Edge(e).Path[0]; got != want {
				t.Errorf("%s %s: field at %v, want %v", name, dir, got, want)
			}
		}
	}
}
