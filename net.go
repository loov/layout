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
		if edge.Net == "" || edge.loop() || edge.Label != "" {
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
	ids := wireIDs(l.Graph.Edges)
	byID := map[int]*Wire{}
	var order []int
	for i, edge := range l.Graph.Edges {
		path := l.Edges[i].Path
		if ids[i] < 0 || edge.Invisible || len(path) < 2 {
			continue
		}
		w := byID[ids[i]]
		if w == nil {
			w = &Wire{Net: edge.Net}
			byID[ids[i]] = w
			order = append(order, ids[i])
		}
		for a, b := range path.Segments() {
			if a != b {
				w.Segments = append(w.Segments, [2]Vector{a, b})
			}
		}
	}
	for _, id := range order {
		w := byID[id]
		w.Segments = joinRuns(w.Segments)
		w.Junctions = junctionsOf(w.Segments)
		l.Wires = append(l.Wires, *w)
		l.Junctions = append(l.Junctions, w.Junctions...)
	}
}

// port is an end of an edge of a net: a field of a node, or the node
// itself
type port struct {
	node  *Node
	field string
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
func (s portSets) join(edge *Edge) bool {
	a, b := s.root(port{edge.From, edge.FromField}), s.root(port{edge.To, edge.ToField})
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
func wireIDs(edges []*Edge) []int {
	sets := portSets{}
	for _, edge := range edges {
		if netEdge(edge) {
			sets.join(edge)
		}
	}
	first := map[port]int{}
	ids := make([]int, len(edges))
	for i, edge := range edges {
		ids[i] = -1
		if !netEdge(edge) {
			continue
		}
		r := sets.root(port{edge.From, edge.FromField})
		if _, ok := first[r]; !ok {
			first[r] = i
		}
		ids[i] = first[r]
	}
	return ids
}

// joinRuns joins the horizontal and the vertical segments along one line
// that overlap or touch, each from its lower end to its higher, and keeps
// the others, which only splines other than orthogonal ones have
func joinRuns(segments [][2]Vector) [][2]Vector {
	type line struct {
		vertical bool
		at       Length
	}
	runs := map[line][][2]Length{}
	var lines []line
	var out [][2]Vector
	for _, s := range segments {
		a, b := s[0], s[1]
		var k line
		var lo, hi Length
		switch {
		case a.Y == b.Y:
			k, lo, hi = line{false, a.Y}, min(a.X, b.X), max(a.X, b.X)
		case a.X == b.X:
			k, lo, hi = line{true, a.X}, min(a.Y, b.Y), max(a.Y, b.Y)
		default:
			out = append(out, s)
			continue
		}
		if runs[k] == nil {
			lines = append(lines, k)
		}
		runs[k] = append(runs[k], [2]Length{lo, hi})
	}
	slices.SortStableFunc(lines, func(a, b line) int {
		if a.vertical != b.vertical {
			if a.vertical {
				return 1
			}
			return -1
		}
		return cmp.Compare(a.at, b.at)
	})
	for _, k := range lines {
		spans := runs[k]
		slices.SortFunc(spans, func(a, b [2]Length) int { return cmp.Compare(a[0], b[0]) })
		cur := spans[0]
		flush := func() {
			if k.vertical {
				out = append(out, [2]Vector{{k.at, cur[0]}, {k.at, cur[1]}})
			} else {
				out = append(out, [2]Vector{{cur[0], k.at}, {cur[1], k.at}})
			}
		}
		for _, s := range spans[1:] {
			if s[0] <= cur[1] {
				cur[1] = max(cur[1], s[1])
				continue
			}
			flush()
			cur = s
		}
		flush()
	}
	return out
}

// junctionsOf returns the points where three or more runs of a wire meet:
// the ends of segments, each a run, and the points inside a segment, two
// runs, where another ends
func junctionsOf(segments [][2]Vector) []Vector {
	var ends []Vector
	arms := map[Vector]int{}
	for _, s := range segments {
		for _, p := range s {
			if arms[p] == 0 {
				ends = append(ends, p)
			}
			arms[p]++
		}
	}
	var out []Vector
	for _, p := range ends {
		n := arms[p]
		for _, s := range segments {
			if p != s[0] && p != s[1] && onSegment(p, s[0], s[1]) {
				n += 2
			}
		}
		if n >= 3 {
			out = append(out, p)
		}
	}
	return out
}

// onSegment reports whether p lies on the segment from a to b, which runs
// along an axis
func onSegment(p, a, b Vector) bool {
	return a.X == b.X && p.X == a.X && min(a.Y, b.Y) <= p.Y && p.Y <= max(a.Y, b.Y) ||
		a.Y == b.Y && p.Y == a.Y && min(a.X, b.X) <= p.X && p.X <= max(a.X, b.X)
}

// withoutNetLoops returns the graph without the edges of nets, see
// Edge.Net, between ports that the edges of nets before them already
// join, and which edges those are, nil when there are none, see
// portSets.
func withoutNetLoops(graph *Graph) (*Graph, map[int]bool) {
	sets := portSets{}
	var loops map[int]bool
	for i, edge := range graph.Edges {
		if !netEdge(edge) || sets.join(edge) {
			continue
		}
		if loops == nil {
			loops = map[int]bool{}
		}
		loops[i] = true
	}
	if loops == nil {
		return graph, nil
	}
	trimmed := *graph
	trimmed.Edges = nil
	for i, edge := range graph.Edges {
		if !loops[i] {
			trimmed.Edges = append(trimmed.Edges, edge)
		}
	}
	return &trimmed, loops
}

// restoreEdges gives the layout of the graph without the edges of loops,
// see withoutNetLoops, the edges of graph, those of loops with no path
func (l *Layout) restoreEdges(graph *Graph, loops map[int]bool) {
	paths := l.Edges
	l.Edges = nil
	for i := range graph.Edges {
		if loops[i] {
			l.Edges = append(l.Edges, EdgePath{})
			continue
		}
		l.Edges = append(l.Edges, paths[0])
		paths = paths[1:]
	}
	l.Graph.Edges = graph.Edges
	l.edgeIndex = indexOf(graph.Edges)
}
