package layout

import "slices"

// straightenJogs takes out the short jogs at the ends of edges where what
// lies past the jog hangs on the rest of the graph by that edge alone, a
// part with a label of its own, say: it moves across by the jog, when
// that makes the drawing no larger and Diagnose scores it no worse.
// Compaction keeps such a jog, as straightening it doesn't shrink the
// drawing, and positioning puts width first, see hier.Graph.AlignPorts.
func straightenJogs(l *Layout) {
	if len(l.Graph.Clusters) > 0 {
		return // moving nodes could take them out of their clusters
	}
	limit := 2 * l.Graph.EdgePadding
	area := func() Length {
		lo, hi := l.Bounds()
		return (hi.X - lo.X) * (hi.Y - lo.Y)
	}
	best, base := area(), Diagnose(l).Score()
	for i, edge := range l.Graph.Edges {
		for _, start := range []bool{false, true} {
			path := l.Edges[i].Path
			n := len(path)
			if n < 4 || edge.From == edge.To {
				break
			}
			node := edge.To
			q := [4]Vector{path[n-4], path[n-3], path[n-2], path[n-1]}
			if start {
				node = edge.From
				q = [4]Vector{path[3], path[2], path[1], path[0]}
			}
			d, ok := jogAt(q, limit)
			if !ok {
				continue
			}
			part := hangingPart(l, i, node)
			if part == nil {
				continue
			}
			if crowds(l, part, d) {
				continue
			}
			saved := saveLayout(l)
			movePart(l, part, d)
			p := l.Edges[i].Path
			if start {
				p[0], p[1] = p[0].Add(d), p[1].Add(d)
			} else {
				p[n-1], p[n-2] = p[n-1].Add(d), p[n-2].Add(d)
			}
			l.Edges[i].Path = simplifyPath(p)
			if a, score := area(), Diagnose(l).Score(); a <= best && score <= base {
				best, base = a, score
				continue
			}
			restoreLayout(l, saved)
		}
	}
}

// jogAt returns how far the end q[3] moves across to line up with q[1],
// when q runs along a line, jogs across by at most limit, and runs on
// along the first line to the end
func jogAt(q [4]Vector, limit Length) (Vector, bool) {
	switch {
	case horizontal(q[0], q[1]) && vertical(q[1], q[2]) && horizontal(q[2], q[3]):
		if d := q[1].Y - q[2].Y; d != 0 && d.Abs() <= limit {
			return Vector{Y: d}, true
		}
	case vertical(q[0], q[1]) && horizontal(q[1], q[2]) && vertical(q[2], q[3]):
		if d := q[1].X - q[2].X; d != 0 && d.Abs() <= limit {
			return Vector{X: d}, true
		}
	}
	return Vector{}, false
}

// hangingPart returns the indexes of the nodes that hang on the rest of
// the graph by edge e at node alone, node among them: those it reaches
// along the other edges; nil when they reach the other end of e too, or
// are more than a few
func hangingPart(l *Layout, e int, node *Node) []int {
	const most = 4
	other := l.Graph.Edges[e].From
	if other == node {
		other = l.Graph.Edges[e].To
	}
	seen := map[*Node]bool{node: true}
	todo := []*Node{node}
	for len(todo) > 0 {
		n := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for j, edge := range l.Graph.Edges {
			if j == e || edge.From != n && edge.To != n {
				continue
			}
			for _, next := range []*Node{edge.From, edge.To} {
				if seen[next] {
					continue
				}
				if next == other || len(seen) == most {
					return nil
				}
				seen[next] = true
				todo = append(todo, next)
			}
		}
	}
	var out []int
	for n := range seen {
		out = append(out, l.nodeIndex[n])
	}
	return out
}

// crowds reports whether the nodes of part, moved by d, come closer to
// the others than the padding between nodes
func crowds(l *Layout, part []int, d Vector) bool {
	pad := min(l.Graph.NodePadding, l.Graph.RowPadding) / 2
	for _, i := range part {
		r := l.Nodes[i].node().rect()
		r = rect{r.Min.Add(d), r.Max.Add(d)}.grow(pad)
		for j := range l.Nodes {
			if !slices.Contains(part, j) && r.overlaps(l.Nodes[j].node().rect().grow(pad), 0) {
				return true
			}
		}
	}
	return false
}

// movePart moves the nodes of part by d, with the edges between them
func movePart(l *Layout, part []int, d Vector) {
	in := map[*Node]bool{}
	for _, i := range part {
		l.Nodes[i].Center = l.Nodes[i].Center.Add(d)
		in[l.Graph.Nodes[i]] = true
	}
	for i, edge := range l.Graph.Edges {
		if !in[edge.From] || !in[edge.To] {
			continue
		}
		e := &l.Edges[i]
		for j := range e.Path {
			e.Path[j] = e.Path[j].Add(d)
		}
		for _, v := range []*Vector{&e.LabelCenter, &e.HeadLabelCenter, &e.TailLabelCenter} {
			*v = v.Add(d)
		}
	}
}

// clearMarkedEnds moves the junctions of the edges of a net out from
// under the marker at an end they share, which would hide the dot: where
// an edge joins the last run of another, which has a marker at the end,
// closer to it than 2*EdgePadding and a little, the run that joins moves
// back, when Diagnose scores it no worse.
func clearMarkedEnds(l *Layout) {
	room := 2*l.Graph.EdgePadding + 2*Point
	base := Diagnose(l).Score()
	for i, marked := range l.Graph.Edges {
		path := l.Edges[i].Path
		n := len(path)
		if marked.Net == "" || !marked.HeadMarker().Drawn() || n < 2 {
			continue
		}
		end, from := path[n-1], path[n-2]
		run := from.Sub(end)
		if run.Len() <= room {
			continue
		}
		back := run.Scale(room / run.Len())
		for j, edge := range l.Graph.Edges {
			p := l.Edges[j].Path
			m := len(p)
			if j == i || edge.Net == "" || m < 4 || p[m-1] != end {
				continue
			}
			// p joins the run of marked at p[m-2], across it from p[m-3],
			// which it reaches along it
			joint := p[m-2]
			if joint == end || !onSegment(joint, from, end) || joint.Sub(end).Len() >= room {
				continue
			}
			if across := p[m-3].Sub(joint); across.Dot(run) != 0 || p[m-4].Sub(p[m-3]).Cross(run) != 0 {
				continue
			}
			saved := saveLayout(l)
			d := end.Add(back).Sub(p[m-2])
			p[m-2], p[m-3] = p[m-2].Add(d), p[m-3].Add(d)
			if score := Diagnose(l).Score(); score <= base {
				base = score
				continue
			}
			restoreLayout(l, saved)
		}
	}
}
