package layout

import (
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

// junctions returns where the edges of nets that run as trees branch, see
// Edge.Net: where two of the edges that merge at their start part, but
// at the start itself
func junctions(l *Layout) []Vector {
	stars := map[int][]Path{}
	var ids []int
	for i, edge := range l.Graph.Edges {
		at := l.Edges[i]
		if edge.Net == "" || at.Merged.Start == 0 || len(at.Path) < 2 {
			continue
		}
		if stars[at.Merged.Start] == nil {
			ids = append(ids, at.Merged.Start)
		}
		stars[at.Merged.Start] = append(stars[at.Merged.Start], at.Path)
	}

	var out []Vector
	for _, id := range ids {
		paths := stars[id]
		for i, a := range paths {
			for _, b := range paths[i+1:] {
				p, ok := parting(a, b)
				if ok && p != a[0] && !slices.Contains(out, p) {
					out = append(out, p)
				}
			}
		}
	}
	return out
}

// parting returns where two orthogonal paths from the same start part,
// the last point they run through together; false when they don't start
// together, or one runs along the other to its end
func parting(a, b Path) (Vector, bool) {
	if len(a) < 2 || len(b) < 2 || a[0] != b[0] {
		return Vector{}, false
	}
	at := a[0]
	i, j := 1, 1 // the points a and b head to next
	for i < len(a) && j < len(b) {
		da, db := a[i].Sub(at), b[j].Sub(at)
		if da.IsZero() {
			i++
			continue
		}
		if db.IsZero() {
			j++
			continue
		}
		if da.Unit() != db.Unit() {
			return at, true
		}
		// on to the nearer of the two points
		if da.Len() <= db.Len() {
			at = a[i]
		} else {
			at = b[j]
		}
	}
	return at, false
}
