package layout

import "slices"

// straightenJogs takes out the short jogs at the ends of edges where what
// lies past the jog hangs on the rest of the graph by that edge alone, a
// part with a label of its own, say: it moves across by the jog, when
// that makes the drawing no larger and Diagnose scores it no worse.
// Compaction keeps such a jog, as straightening it doesn't shrink the
// drawing, and positioning puts width first, see hier.Graph.AlignPorts.
func straightenJogs(l *Layout, free bool) {
	if len(l.Graph.Clusters) > 0 {
		return // moving nodes could take them out of their clusters
	}
	limit := 2 * l.Graph.EdgePadding
	best, base := l.area(), Diagnose(l).Score()
	for i, edge := range l.Graph.Edges {
		for _, start := range []bool{false, true} {
			path := l.Edges[i].Path
			n := len(path)
			if n < 4 || edge.From == edge.To {
				break
			}
			node := edge.To
			if start {
				node = edge.From
			}
			q := endQuad(path, start)
			d, ok := jogAt(q, limit)
			if !ok {
				continue
			}
			part := hangingPart(l, i, node)
			if part == nil {
				continue
			}
			if blocksMove(l, part, d, free) {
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
			if a, score := l.area(), Diagnose(l).Score(); a <= best && score <= base {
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

// blocksMove checks node spacing and the rank ties kept by compact.
func blocksMove(l *Layout, part []int, d Vector, free bool) bool {
	across := func(p Vector) Length {
		if l.Graph.RankDir.Sideways() {
			return p.X
		}
		return p.Y
	}
	pad := min(l.Graph.NodePadding, l.Graph.RowPadding) / 2
	for _, i := range part {
		r := l.Nodes[i].node().rect()
		r = rect{r.Min.Add(d), r.Max.Add(d)}.grow(pad)
		for j := range l.Nodes {
			if slices.Contains(part, j) {
				continue
			}
			if !free && across(d) != 0 && across(l.Nodes[i].Center) == across(l.Nodes[j].Center) {
				return true
			}
			if r.overlaps(l.Nodes[j].node().rect().grow(pad), 0) {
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
		if !netEdge(marked) || !marked.HeadMarker().Drawn() || n < 2 {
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
			if j == i || !netEdge(edge) || m < 4 || p[m-1] != end {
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

// endQuad returns the last four points of path, or with start the first
// four reversed, so that q[3] is the end either way.
func endQuad(path []Vector, start bool) [4]Vector {
	if start {
		return [4]Vector{path[3], path[2], path[1], path[0]}
	}
	n := len(path)
	return [4]Vector{path[n-4], path[n-3], path[n-2], path[n-1]}
}

// liftRuns takes out the short jogs where an edge of a net leaves a node
// and steps across to the run of its wire: it moves the run in line with
// the node, the runs of the wire that run on from it, and the parts that
// hang off them, see hangingPort, when that makes the drawing no larger
// and Diagnose scores it no worse. A part that hangs off a wire, such as
// a capacitor to ground, holds the run below it, which straightenJogs
// can't move, as the part hangs by the wire and not by one edge.
func liftRuns(l *Layout, free bool) {
	if len(l.Graph.Clusters) > 0 {
		return // moving nodes could take them out of their clusters
	}
	// a part takes a row past a run it hangs off, so its jog is longer
	limit := l.Graph.NodePadding + 2*l.Graph.EdgePadding
	ids := l.Graph.wireIDs()
	best, base := l.area(), Diagnose(l).Score()
	for i := range l.Graph.Edges {
		for _, start := range []bool{false, true} {
			path := l.Edges[i].Path
			n := len(path)
			if ids[i] < 0 || n < 4 {
				break
			}
			q := endQuad(path, start)
			d, ok := jogAt(q, limit)
			if !ok {
				continue
			}
			saved := saveLayout(l)
			if !moveRun(l, ids, ids[i], q[0], q[1], d.Scale(-1), free) {
				restoreLayout(l, saved)
				continue
			}
			if a, score := l.area(), Diagnose(l).Score(); a <= best && score <= base {
				best, base = a, score
				continue
			}
			restoreLayout(l, saved)
		}
	}
}

// moveRun moves the run of wire from a to b by m across it, with the
// runs of the wire along the same line that touch it, and the parts that
// hang off them; false when a part that hangs off them can't move along,
// as it has ends elsewhere or would crowd others, see blocksMove
func moveRun(l *Layout, ids []int, wire int, a, b Vector, m Vector, free bool) bool {
	along := horizontal(a, b)
	line := func(p Vector) Length {
		if along {
			return p.Y
		}
		return p.X
	}
	pos := func(p Vector) Length {
		if along {
			return p.X
		}
		return p.Y
	}
	at := line(a)

	// the span of the runs along the line that touch a to b
	lo, hi := min(pos(a), pos(b)), max(pos(a), pos(b))
	for grown := true; grown; {
		grown = false
		for i, p := range l.Edges {
			if ids[i] != wire {
				continue
			}
			for s, t := range p.Path.Segments() {
				if s == t || line(s) != at || line(t) != at {
					continue
				}
				slo, shi := min(pos(s), pos(t)), max(pos(s), pos(t))
				if slo <= hi && shi >= lo && (slo < lo || shi > hi) {
					lo, hi, grown = min(lo, slo), max(hi, shi), true
				}
			}
		}
	}
	on := func(p Vector) bool { return line(p) == at && lo <= pos(p) && pos(p) <= hi }

	// the parts that hang off the run, by their ends on it
	fields := map[*Node][]string{} // see hangingPort
	for _, edge := range l.Graph.Edges {
		if !edge.Invisible && edge.From != edge.To {
			fields[edge.From] = append(fields[edge.From], edge.FromField)
			fields[edge.To] = append(fields[edge.To], edge.ToField)
		}
	}
	var parts []int
	for i, edge := range l.Graph.Edges {
		p := l.Edges[i].Path
		if ids[i] != wire || len(p) < 2 {
			continue
		}
		for _, end := range []struct {
			node  *Node
			stub  Vector
			start bool
		}{{edge.From, p[1], true}, {edge.To, p[len(p)-2], false}} {
			k := l.nodeIndex[end.node]
			if !on(end.stub) || slices.Contains(parts, k) || hangingPort(l.Graph, end.node, fields[end.node]) == "" {
				continue
			}
			parts = append(parts, k)
		}
	}
	// every end of a part that hangs must be on the run, and no end of a
	// node that stays may be, which the run would leave
	for i, edge := range l.Graph.Edges {
		p := l.Edges[i].Path
		if len(p) < 2 {
			continue
		}
		for _, end := range []struct {
			node     *Node
			at, stub Vector
		}{{edge.From, p[0], p[1]}, {edge.To, p[len(p)-1], p[len(p)-2]}} {
			hangs := slices.Contains(parts, l.nodeIndex[end.node])
			if hangs && (ids[i] != wire || !on(end.stub)) || !hangs && ids[i] == wire && on(end.at) {
				return false
			}
		}
	}
	if blocksMove(l, parts, m, free) {
		return false
	}

	for _, k := range parts {
		l.Nodes[k].Center = l.Nodes[k].Center.Add(m)
	}
	for i, edge := range l.Graph.Edges {
		if ids[i] != wire {
			continue
		}
		p := l.Edges[i].Path
		moved := make([]bool, len(p))
		for j, pt := range p {
			moved[j] = on(pt)
		}
		for j := range p {
			if moved[j] {
				p[j] = p[j].Add(m)
			}
		}
		// the ends at parts that hang move with them, once
		if !moved[0] && slices.Contains(parts, l.nodeIndex[edge.From]) {
			p[0] = p[0].Add(m)
		}
		if !moved[len(p)-1] && slices.Contains(parts, l.nodeIndex[edge.To]) {
			p[len(p)-1] = p[len(p)-1].Add(m)
		}
		l.Edges[i].Path = simplifyPath(p)
	}
	return true
}
