package layout

import (
	"cmp"
	"slices"
)

// netStars groups the edges of each net, see Edge.Net, that start at one
// port and run one way down the ranks, as a star: they merge at their
// start, see Graph.MergeEdges, and run along a trunk, see netTrunks.
// Edges along a rank go with those that leave the port the way they do,
// down from the bottom and up from the top, as they turn back in the
// channel there, see flatPortPath; others along a rank and labeled edges
// stay apart.
func (c *hierComponent) netStars() {
	type star struct {
		net   string
		node  *lnode
		field string
		port  Compass
		below bool
	}
	edges := map[star][]*ledge{}
	var keys []star
	for _, edge := range c.graphdef.Edges {
		from, to := c.hends(edge)
		if !netEdge(&edge.Edge) || edge.loop() || edge.hasLabel() {
			continue
		}
		below := from.Rank < to.Rank
		if from.Rank == to.Rank {
			switch fieldSide(edge.FromPort) {
			case South:
				below = true
			case North:
				below = false
			default:
				continue
			}
			if fieldSide(edge.ToPort) == CompassAuto {
				continue
			}
		}
		k := star{edge.Net, edge.From, edge.FromField, edge.FromPort, below}
		if edges[k] == nil {
			keys = append(keys, k)
		}
		edges[k] = append(edges[k], edge)
	}

	base := 0
	for _, m := range c.graphdef.merged {
		base = max(base, m[0], m[1])
	}
	for _, k := range keys {
		if len(edges[k]) < 2 {
			continue
		}
		base++
		if c.graphdef.stars == nil {
			c.graphdef.stars = map[*ledge]int{}
		}
		for _, edge := range edges[k] {
			c.graphdef.merged[edge] = [2]int{base, 0}
			c.graphdef.stars[edge] = base
		}

		// edges to the same port are one wire, which merges at its end too
		type end struct {
			node  *lnode
			field string
			port  Compass
		}
		same := map[end][]*ledge{}
		var ends []end
		for _, edge := range edges[k] {
			e := end{edge.To, edge.ToField, edge.ToPort}
			if same[e] == nil {
				ends = append(ends, e)
			}
			same[e] = append(same[e], edge)
		}
		for _, e := range ends {
			if len(same[e]) < 2 {
				continue
			}
			base++
			for _, edge := range same[e] {
				m := c.graphdef.merged[edge]
				m[1] = base
				c.graphdef.merged[edge] = m
			}
		}
	}
}

// netTrunks runs the edges of each net star along one trunk: past every
// rank they cross, where the longest of them crosses it, so that they
// leave it where they turn to their ends, rather than run side by side
func (c *hierComponent) netTrunks() {
	if len(c.graphdef.stars) == 0 {
		return
	}
	trunks := map[int]*ledge{}
	for _, edge := range c.graphdef.Edges {
		star := c.graphdef.stars[edge]
		if star == 0 || edge.flat {
			continue
		}
		if t := trunks[star]; t == nil || len(edge.Path) > len(t.Path) {
			trunks[star] = edge
		}
	}
	for _, edge := range c.graphdef.Edges {
		trunk := trunks[c.graphdef.stars[edge]]
		if trunk == nil || trunk == edge || edge.flat {
			continue
		}
		// the points between the ends are a rank each, from the start
		for i := 1; i+1 < len(edge.Path) && i+1 < len(trunk.Path); i++ {
			if edge.Path[i].Y == trunk.Path[i].Y {
				edge.Path[i].X = trunk.Path[i].X
			}
		}
	}
}

// finishWires collects the wires of the nets, see Edge.Net, in the order they
// first come in the edges, named after the Net of the first: the paths of
// their drawn edges as one set of segments, runs along a line that
// overlap or touch joined, and the junctions, where three or more runs of
// the wire meet. Edges that share a port are one wire whatever their
// Net, see portSets; wires that cross without either ending there don't
// join.
func (l *Layout) finishWires() {
	if !slices.ContainsFunc(l.Graph.Edges, netEdge) {
		return
	}
	l.collectWires(l.Graph.wireIDs(), true)
}

// Only the final drawing needs junctions and separate marker strokes.
func (l *Layout) collectWires(ids []int, draw bool) {
	groups := make(map[int][]int)
	var order []int
	for i, id := range ids {
		if id < 0 || len(l.Edges[i].Path) < 2 {
			continue
		}
		if groups[id] == nil {
			order = append(order, id)
		}
		groups[id] = append(groups[id], i)
	}
	for _, id := range order {
		indices := groups[id]
		w := Wire{Net: l.Graph.Edges[indices[0]].Net}
		var original [][2]Vector
		var marked bool
		for _, i := range indices {
			edge := l.Graph.Edges[i]
			if edge.AsWire() {
				if w.style == nil {
					w.style = edge
				}
			} else {
				marked = true
			}
			original = appendRuns(original, l.Edges[i].Path)
		}
		w.Segments = joinRuns(original)
		if draw {
			w.Junctions = junctionsOf(original, w.Segments)
		}
		if draw && marked && w.style != nil {
			// Edges with arrows have their own strokes.
			var plain [][2]Vector
			for _, i := range indices {
				if l.Graph.Edges[i].AsWire() {
					plain = appendRuns(plain, l.Edges[i].Path)
				}
			}
			w.plain = joinRuns(plain)
		}
		l.Wires = append(l.Wires, w)
		l.Junctions = append(l.Junctions, w.Junctions...)
	}
}

// AsWire reports whether an edge is drawn as a shared stroke without arrows.
func (edge *Edge) AsWire() bool {
	return netEdge(edge) && !edge.HeadMarker().Drawn() && !edge.ArrowTail.Drawn()
}

// Stroke returns the first edge that supplies the shared stroke style
// and the segments it covers. Both are nil if every edge has markers.
func (w Wire) Stroke() (*Edge, [][2]Vector) {
	if w.style == nil {
		return nil, nil
	}
	if w.plain != nil {
		return w.style, w.plain
	}
	return w.style, w.Segments
}

// A straight-through vertex inside one path cannot create a junction.
// Keep bends and endpoints even where separate paths continue a run.
func appendRuns(out [][2]Vector, path Path) [][2]Vector {
	start := len(out)
	for a, b := range path.Segments() {
		if a == b {
			continue
		}
		if len(out) > start && onSegment(a, out[len(out)-1][0], b) {
			out[len(out)-1][1] = b
		} else {
			out = append(out, [2]Vector{a, b})
		}
	}
	return out
}

// port is an end of an edge of a net: a field of a node, or the node
// itself
type port struct {
	node  *Node
	field string
	side  Compass
}

// A named pin is the same terminal from every approach. On a node
// without a named pin, explicit compass points are distinct terminals.
func terminal(node *Node, field string, side Compass) port {
	if field != "" {
		side = CompassAuto
	}
	return port{node, field, side}
}
func (g *Graph) terminals(e *Edge) (port, port) {
	// An explicit path supplies the attachment geometry. Its logical
	// pin need not also have a record field or a physical Port.
	if len(e.Pos) >= 2 && pinned(g) {
		return terminal(e.From, e.FromField, e.FromPort), terminal(e.To, e.ToField, e.ToPort)
	}
	return terminal(e.From, g.fieldName(e.From, e.FromField), e.FromPort), terminal(e.To, g.fieldName(e.To, e.ToField), e.ToPort)
}

// portSets holds the ports that edges of nets join, as sets that each
// point towards their root
type portSets map[port]port

func (s portSets) root(p port) port {
	q, ok := s[p]
	if !ok || q == p {
		return p
	}
	r := s.root(q)
	s[p] = r
	return r
}

// join joins the ports of the ends of edge, false when they already are
func (s portSets) join(a, b port) bool {
	a, b = s.root(a), s.root(b)
	if a == b {
		return false
	}
	s[a] = b
	return true
}

// netEdge reports whether the edge is drawn as part of a wire
func netEdge(edge *Edge) bool { return edge.Net != "" && !edge.Invisible }

// wireIDs returns for each edge which wire it is part of, the index of
// the first edge of the wire, or -1 for an edge of no net: edges of nets
// that share a port are one wire
func (graph *Graph) wireIDs() []int {
	edges := graph.Edges
	sets := portSets{}
	for _, edge := range edges {
		if netEdge(edge) {
			sets.join(graph.terminals(edge))
		}
	}
	first := map[port]int{}
	ids := make([]int, len(edges))
	for i, edge := range edges {
		ids[i] = -1
		if !netEdge(edge) {
			continue
		}
		a, _ := graph.terminals(edge)
		r := sets.root(a)
		if _, ok := first[r]; !ok {
			first[r] = i
		}
		ids[i] = first[r]
	}
	return ids
}

// joinRuns joins overlapping and touching spans on each line. Keep
// the original endpoints so that joining never moves a branch.
func joinRuns(segments [][2]Vector) [][2]Vector {
	type line struct {
		vertical  bool
		slope, at Length
	}
	runs := map[line][][2]Vector{}
	var lines []line
	less := func(a, b Vector) int {
		if a.X == b.X {
			return cmp.Compare(a.Y, b.Y)
		}
		return cmp.Compare(a.X, b.X)
	}
	for _, s := range segments {
		a, b := s[0], s[1]
		if less(a, b) > 0 {
			a, b = b, a
		}
		var k line
		if a.X == b.X {
			k.vertical, k.at = true, a.X
		} else {
			k.slope = (b.Y - a.Y) / (b.X - a.X)
			k.at = a.Y - k.slope*a.X
		}
		if runs[k] == nil {
			lines = append(lines, k)
		}
		runs[k] = append(runs[k], [2]Vector{a, b})
	}
	slices.SortStableFunc(lines, func(a, b line) int {
		if a.vertical != b.vertical {
			if a.vertical {
				return 1
			}
			return -1
		}
		if a.slope != b.slope {
			return cmp.Compare(a.slope, b.slope)
		}
		return cmp.Compare(a.at, b.at)
	})
	var out [][2]Vector
	for _, k := range lines {
		spans := runs[k]
		slices.SortFunc(spans, func(a, b [2]Vector) int { return less(a[0], b[0]) })
		cur := spans[0]
		for _, s := range spans[1:] {
			if less(s[0], cur[1]) > 0 {
				out = append(out, cur)
				cur = s
			} else if less(s[1], cur[1]) > 0 {
				cur[1] = s[1]
			}
		}
		out = append(out, cur)
	}
	return out
}

// junctionsOf counts arms on joined runs at original endpoints. Joining
// can hide all four ends at a branch. A plain crossing has no end there.
func junctionsOf(original, joined [][2]Vector) []Vector {
	seen := map[Vector]bool{}
	var out []Vector
	for _, segment := range original {
		for _, p := range segment {
			if seen[p] {
				continue
			}
			seen[p] = true
			arms := 0
			for _, s := range joined {
				if p == s[0] || p == s[1] {
					arms++
				} else if onSegment(p, s[0], s[1]) {
					arms += 2
				}
			}
			if arms >= 3 {
				out = append(out, p)
			}
		}
	}
	return out
}

// onSegment reports whether p lies between a and b on their line.
func onSegment(p, a, b Vector) bool {
	return p.X >= min(a.X, b.X) && p.X <= max(a.X, b.X) && p.Y >= min(a.Y, b.Y) && p.Y <= max(a.Y, b.Y) && p.Sub(a).Cross(b.Sub(a)) == 0
}

// drawingEdges lays out each definition once. A net also leaves out
// connections between ports already joined by a path.
func drawingEdges(graph *Graph) (*Graph, map[int]int) {
	sets := portSets{}
	first := make(map[*Edge]int, len(graph.Edges))
	var omitted map[int]int
	for i, e := range graph.Edges {
		j, seen := first[e]
		if !seen {
			first[e] = i
		}
		if netEdge(e) {
			if sets.join(graph.terminals(e)) {
				continue
			}
			j = -1
		} else if !seen {
			continue
		}
		if omitted == nil {
			omitted = map[int]int{}
		}
		omitted[i] = j
	}
	if omitted == nil {
		return graph, nil
	}
	g := *graph
	g.Edges = make([]*Edge, 0, len(graph.Edges)-len(omitted))
	for i, e := range graph.Edges {
		if _, skip := omitted[i]; !skip {
			g.Edges = append(g.Edges, e)
		}
	}
	return &g, omitted
}

// restoreEdges keeps a slot for each occurrence. Only redundant net
// connections have empty paths.
func (l *Layout) restoreEdges(graph *Graph, omitted map[int]int) {
	paths := l.Edges
	l.Edges = make([]EdgePath, len(graph.Edges))
	for i := range graph.Edges {
		if j, skip := omitted[i]; skip {
			if j >= 0 {
				l.Edges[i] = l.Edges[j]
				l.Edges[i].Path = slices.Clone(l.Edges[j].Path)
			}
			continue
		}
		l.Edges[i], paths = paths[0], paths[1:]
	}
	l.Graph.Edges = slices.Clone(graph.Edges)
	l.edgeIndex = indexOf(graph.Edges)
}
