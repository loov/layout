package layout

import "testing"

// TestPortAt places a port on a 40 by 60 node, 12 down its west side,
// as the node turns
func TestPortAt(t *testing.T) {
	p := Port{Name: "in", Side: West, Offset: 12}
	for _, tc := range []struct {
		o      Orientation
		radius Vector // as turned
		want   Vector
		side   Compass
	}{
		{Upright, Vector{20, 30}, Vector{-20, -18}, West},
		{Mirrored, Vector{20, 30}, Vector{20, -18}, East},
		// a quarter clockwise: on the top, 12 from the right
		{Turned90, Vector{30, 20}, Vector{18, -20}, North},
		{Turned180, Vector{20, 30}, Vector{20, 18}, East},
		{Turned270, Vector{30, 20}, Vector{-18, 20}, South},
	} {
		d, side := p.at(tc.radius, tc.o)
		if d != tc.want || side != tc.side {
			t.Errorf("%v: at %v on %q, want %v on %q", tc.o, d, side, tc.want, tc.side)
		}
	}
}

// TestPorts lays out a part whose insides the caller draws, with ports at
// exact spots and stubs on its top and bottom with no edges, in every
// rankdir: the ports are where they say on the node, the edges end at
// them, and nothing else enters the room of the stubs
func TestPorts(t *testing.T) {
	for _, dir := range []RankDir{TopToBottom, LeftToRight, BottomToTop, RightToLeft} {
		g := NewDigraph()
		g.RankDir = dir
		g.Splines = SplinesOrtho
		u := g.Node("U")
		u.Shape, u.NoLabel, u.FixedSize = Box, true, true
		u.MinSize = Vector{40, 60}
		u.Ports = []Port{
			{Name: "in", Side: West, Offset: 12},
			{Name: "in2", Side: West, Offset: 48},
			{Name: "out", Side: East, Offset: 30},
			{Name: "vcc", Side: North, Offset: 20, Stub: 15},
			{Name: "gnd", Side: South, Offset: 10, Stub: 15},
		}
		var edges []*Edge
		wire := func(from *Node, fromField string, to *Node, toField string) {
			e := NewEdge(from, to)
			e.FromField, e.ToField = fromField, toField
			g.AddEdge(e)
			edges = append(edges, e)
		}
		a, b, c, d := g.Node("a"), g.Node("b"), g.Node("c"), g.Node("d")
		wire(a, "", u, "in")
		wire(b, "", u, "in2")
		wire(u, "out", c, "")
		wire(u, "out", d, "")
		wire(a, "", c, "") // runs past U

		l, err := Hierarchical(g, Options{})
		if err != nil {
			t.Fatal(err)
		}
		box := l.Node(u)
		if box.Size != u.MinSize {
			t.Errorf("%v: U is %v, want %v", dir, box.Size, u.MinSize)
		}
		want := map[string]Vector{
			"in":  {box.Left(), box.Top() + 12},
			"in2": {box.Left(), box.Top() + 48},
			"out": {box.Right(), box.Top() + 30},
			"vcc": {box.Left() + 20, box.Top()},
			"gnd": {box.Left() + 10, box.Bottom()},
		}
		if len(box.Ports) != len(u.Ports) {
			t.Fatalf("%v: ports %v", dir, box.Ports)
		}
		for i, p := range box.Ports {
			if p.Name != u.Ports[i].Name || p.Side != u.Ports[i].Side || p.Pos.Sub(want[p.Name]).Len() > 0.01 {
				t.Errorf("%v: port %+v, want %v on %q", dir, p, want[p.Name], u.Ports[i].Side)
			}
		}

		ports := map[string]PortBox{}
		for _, p := range box.Ports {
			ports[p.Name] = p
		}
		for _, e := range edges[:4] {
			path := l.Edge(e).Path
			end, name := path[0], e.FromField
			if e.To == u {
				end, name = path[len(path)-1], e.ToField
			}
			if end != ports[name].Pos {
				t.Errorf("%v: %v->%v ends at %v, want port %s at %v", dir, e.From, e.To, end, name, ports[name].Pos)
			}
		}

		// the room of the stubs, a little inside their length
		vcc, gnd := ports["vcc"].Pos, ports["gnd"].Pos
		stubs := []rect{
			{Min: Vector{vcc.X - 1, vcc.Y - 14}, Max: Vector{vcc.X + 1, vcc.Y - 1}},
			{Min: Vector{gnd.X - 1, gnd.Y + 1}, Max: Vector{gnd.X + 1, gnd.Y + 14}},
		}
		for _, r := range stubs {
			for _, n := range g.Nodes {
				if n == u {
					continue
				}
				nb := l.Node(n)
				if r.overlaps(rect{Min: nb.TopLeft(), Max: nb.BottomRight()}, 0) {
					t.Errorf("%v: node %v at %v-%v is in the stub room %v", dir, n, nb.TopLeft(), nb.BottomRight(), r)
				}
			}
			for _, e := range g.Edges {
				if r.hitByPath(l.Edge(e).Path) {
					t.Errorf("%v: %v->%v runs through the stub room %v: %v", dir, e.From, e.To, r, l.Edge(e).Path)
				}
			}
		}

		if diag := Diagnose(l); diag.EdgeThroughNode > 0 || diag.NodeOverlaps > 0 {
			t.Errorf("%v: %v\n%v", dir, diag, diag.Details)
		}
	}
}

func TestClosePorts(t *testing.T) {
	for _, to := range []string{"a", "b"} {
		g := NewGraph()
		g.Shape, g.Splines = Box, SplinesOrtho
		e := g.Edge("a", to)
		e.FromField, e.ToField = "p", "q"
		side := South
		if to == "a" {
			side = North
		}
		for _, n := range g.Nodes {
			n.MinSize, n.FixedSize = Vector{100, 100}, true
			n.Ports = []Port{{Name: "p", Side: side, Offset: 10.45}, {Name: "q", Side: North, Offset: 10.6}}
		}
		l, err := Hierarchical(g, Options{})
		if err != nil {
			t.Fatal(err)
		}
		p := l.Edge(e).Path
		if len(p) < 4 || p[0] != l.Node(e.From).Ports[0].Pos || p[len(p)-1] != l.Node(e.To).Ports[1].Pos || p.Length() < 10 {
			t.Errorf("%v lost its ends or extent %v", e, p)
		}
		for a, b := range p.Segments() {
			if diagonal(a, b) {
				t.Errorf("diagonal in %v", p)
			}
		}
	}
}

func TestCornerPortLoop(t *testing.T) {
	g := NewGraph()
	g.Shape, g.Splines = Box, SplinesOrtho
	e := g.Edge("a", "a")
	n := e.From
	n.MinSize, n.FixedSize = Vector{100, 100}, true
	n.Ports = []Port{{Name: "p", Side: East}, {Name: "q", Side: North, Offset: 100}}
	e.FromField, e.ToField = "p", "q"
	l, err := Hierarchical(g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	p := l.Edge(e).Path
	if len(p) < 4 || p[1].X <= p[0].X || p[len(p)-2].Y >= p[len(p)-1].Y {
		t.Errorf("loop missed the corner approaches %v", p)
	}
}

func TestStubEndpoints(t *testing.T) {
	for _, to := range []string{"a", "b"} {
		for _, side := range []Compass{North, East, CompassAuto} {
			g := NewGraph()
			g.Shape, g.Splines = Box, SplinesOrtho
			e := g.Edge("a", to)
			e.FromField, e.ToPort = "p", side
			for _, n := range g.Nodes {
				n.MinSize, n.FixedSize = Vector{100, 100}, true
				n.Ports = []Port{{Name: "p", Side: East, Offset: 10, Stub: 20}}
			}
			l, err := Hierarchical(g, Options{})
			if err != nil {
				t.Fatal(err)
			}
			p, b := l.Edge(e).Path, l.Node(e.To)
			end := p[len(p)-1]
			if side != CompassAuto && end != b.CompassPoint(side) || end.Sub(b.Boundary(end)).Len() > 0.01 {
				t.Errorf("%v %v ends off body at %v", to, side, p)
			}
		}
	}
}

func TestTiedStubCenters(t *testing.T) {
	for _, dir := range []RankDir{TopToBottom, LeftToRight} {
		g := NewGraph()
		g.Splines = SplinesOrtho
		g.RankDir = dir
		g.Edge("a", "b")
		g.Edge("a", "c")
		g.SameRank = [][]*Node{g.Nodes[1:]}
		side := South
		if dir.Sideways() {
			side = East
		}
		g.Nodes[1].Ports = []Port{{Name: "p", Side: side, Stub: 40}}
		l, err := Hierarchical(g, Options{Ranks: RanksTied})
		if err != nil {
			t.Fatal(err)
		}
		b, c := l.Nodes[1].Center, l.Nodes[2].Center
		if dir.Sideways() && b.X != c.X || !dir.Sideways() && b.Y != c.Y {
			t.Fatalf("centers %v, %v", b, c)
		}
	}
}
