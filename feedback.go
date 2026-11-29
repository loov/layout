package layout

import (
	"cmp"
	"slices"

	"github.com/loov/layout/internal/hier"
)

// feedbackReach is how many nodes a path from the ports on one side of a
// node to those on the other may pass for them to be its feedback, see
// feedbackBands, and feedbackSize how many there may be at most
const (
	feedbackReach = 2
	feedbackSize  = 6
)

// feedbackBand is the nodes on short paths from the ports on the bottom
// of a node, in the frame, back to those on its top, a feedback loop of
// a schematic, and which side of the node along the rank each goes on
type feedbackBand struct {
	node  *lnode
	nodes []*lnode
	// before is set for those before the node along the rank, which
	// sideways is above it
	before map[*lnode]bool
	// reach is how far from their side of the node the ports they lead
	// between go, along it: those that reach further go further out, so
	// that their wires run around the others rather than across them
	reach map[*lnode]Length
}

// feedbackBands finds the feedback loops of the nodes with edges at ports
// on both their top and their bottom, in the frame: the nodes that a path
// leads through from a net at a port on the bottom of the node, see
// pinNets, to one at a port on its top, passing feedbackReach nodes at
// most, and not through the node or its other nets on the way. Layered
// layout would put them ranks past the node, where the edges back run
// along the drawing; schematics draw them beside the node instead, on the
// side of the ports they lead between. The nodes with more pins host
// loops first, of nodes with fewer pins; a node in the loops of several
// goes with the first, and loops of more than feedbackSize nodes stay as
// they are. Only edges of nets count, see Edge.Net: they draw as wires,
// which the loop beside the node needs to read well.
func (c *hierComponent) feedbackBands() []feedbackBand {
	nets := c.pinNets()
	// the nets of each node, and the nodes of each net
	byNode := map[*lnode][]int{}
	byNet := map[int][]*lnode{}
	for p, n := range nets {
		if !slices.Contains(byNode[p.node], n) {
			byNode[p.node] = append(byNode[p.node], n)
		}
		if !slices.Contains(byNet[n], p.node) {
			byNet[n] = append(byNet[n], p.node)
		}
	}
	for _, list := range byNode {
		slices.Sort(list)
	}
	for _, list := range byNet {
		slices.SortFunc(list, func(a, b *lnode) int { return cmp.Compare(c.nodes[a], c.nodes[b]) })
	}

	// the nets at the top and the bottom of each node, and where along
	// the node they are
	type side struct {
		nets []int
		at   map[int][]Length // along the node, by net
	}
	top, bottom := map[*lnode]*side{}, map[*lnode]*side{}
	add := func(sides map[*lnode]*side, node *lnode, field string, port Compass) {
		s := sides[node]
		if s == nil {
			s = &side{at: map[int][]Length{}}
			sides[node] = s
		}
		n := nets[pinKey{node, field}]
		if !slices.Contains(s.nets, n) {
			s.nets = append(s.nets, n)
		}
		x := Length(0)
		if d, ok := c.graphdef.fieldOffset(node, field); ok {
			x = d.X
		}
		s.at[n] = append(s.at[n], x)
	}
	for _, edge := range c.graphdef.Edges {
		if edge.loop() || edge.Net == "" {
			continue
		}
		for _, end := range []struct {
			node  *lnode
			field string
			port  Compass
		}{{edge.From, edge.FromField, edge.FromPort}, {edge.To, edge.ToField, edge.ToPort}} {
			switch fieldSide(end.port) {
			case North:
				add(top, end.node, end.field, end.port)
			case South:
				add(bottom, end.node, end.field, end.port)
			}
		}
	}

	// reach returns how many nodes away from nets each node is, up to
	// feedbackReach, not past node nor the nets in stop
	reach := func(node *lnode, from, stop []int) map[*lnode]int {
		dist := map[*lnode]int{}
		seen := map[int]bool{}
		frontier := slices.Clone(from)
		for _, n := range from {
			seen[n] = true
		}
		for d := 1; d <= feedbackReach && len(frontier) > 0; d++ {
			var next []int
			for _, n := range frontier {
				if d > 1 && slices.Contains(stop, n) {
					continue
				}
				for _, v := range byNet[n] {
					if v == node {
						continue
					}
					if _, ok := dist[v]; ok {
						continue
					}
					dist[v] = d
					for _, m := range byNode[v] {
						if !seen[m] {
							seen[m] = true
							next = append(next, m)
						}
					}
				}
			}
			frontier = next
		}
		return dist
	}

	// passed counts the ports of a node with other nets than those of a
	// loop node, nets, that the wires to its ports pass on their way
	// before the node along the rank, or after it
	passed := func(up, down *side, nets []int, before bool) int {
		count := 0
		for _, s := range []*side{up, down} {
			var own []Length
			for _, n := range nets {
				own = append(own, s.at[n]...)
			}
			if len(own) == 0 {
				continue
			}
			lo, hi := slices.Min(own), slices.Max(own)
			ports := map[Length]bool{} // a port with several edges once
			for n, xs := range s.at {
				if slices.Contains(nets, n) {
					continue
				}
				for _, x := range xs {
					if before && x < lo || !before && x > hi {
						ports[x] = true
					}
				}
			}
			count += len(ports)
		}
		return count
	}

	// the nodes with the most pins host loops first; the nodes of a loop
	// have fewer than its node, so that a part on the loop of a chip
	// doesn't take the chip for its own
	pins := map[*lnode]int{}
	for p := range nets {
		pins[p.node]++
	}
	hosts := slices.Clone(c.graphdef.Nodes)
	slices.SortStableFunc(hosts, func(a, b *lnode) int { return cmp.Compare(pins[b], pins[a]) })

	var bands []feedbackBand
	taken := map[*lnode]bool{}
	for _, node := range hosts {
		up, down := top[node], bottom[node]
		if up == nil || down == nil {
			continue
		}
		fromBottom := reach(node, down.nets, up.nets)
		fromTop := reach(node, up.nets, down.nets)
		band := feedbackBand{node: node, before: map[*lnode]bool{}, reach: map[*lnode]Length{}}
		for _, v := range c.graphdef.Nodes {
			b, okb := fromBottom[v]
			t, okt := fromTop[v]
			if !okb || !okt || b+t > feedbackReach+1 || taken[v] || v == node || pins[v] >= pins[node] {
				continue
			}
			// the side of the ports on node that it leads between
			var sum, lo, hi Length
			var count int
			for _, s := range []*side{up, down} {
				for _, n := range byNode[v] {
					for _, x := range s.at[n] {
						sum += x
						if count == 0 || x < lo {
							lo = x
						}
						if count == 0 || x > hi {
							hi = x
						}
						count++
					}
				}
			}
			band.nodes = append(band.nodes, v)
			band.before[v] = count == 0 || sum <= 0
			// the side its wires pass fewer ports of node to, in the
			// middle that one the ports lead between
			if b, a := passed(up, down, byNode[v], true), passed(up, down, byNode[v], false); a != b {
				band.before[v] = b < a
			}
			band.reach[v] = -lo // from the side after the node
			if band.before[v] {
				band.reach[v] = hi
			}
		}
		if len(band.nodes) == 0 || len(band.nodes) > feedbackSize {
			continue
		}
		taken[node] = true
		for _, v := range band.nodes {
			taken[v] = true
		}
		bands = append(bands, band)
	}
	return bands
}

// pinKey is a port of a node, the field an end is at, "" for the node
type pinKey struct {
	node  *lnode
	field string
}

// pinNets returns the net of each port that edges of nets end at, see
// Edge.Net: the ports that they join, as a schematic joins pins
func (c *hierComponent) pinNets() map[pinKey]int {
	parent := map[pinKey]pinKey{}
	var find func(p pinKey) pinKey
	find = func(p pinKey) pinKey {
		q, ok := parent[p]
		if !ok || q == p {
			parent[p] = p
			return p
		}
		r := find(q)
		parent[p] = r
		return r
	}
	var pins []pinKey
	for _, edge := range c.graphdef.Edges {
		if edge.Net == "" {
			continue
		}
		a, b := pinKey{edge.From, edge.FromField}, pinKey{edge.To, edge.ToField}
		for _, p := range []pinKey{a, b} {
			if _, ok := parent[p]; !ok {
				pins = append(pins, p)
			}
		}
		parent[find(a)] = find(b)
	}
	ids := map[pinKey]int{}
	nets := map[pinKey]int{}
	for _, p := range pins {
		r := find(p)
		if _, ok := ids[r]; !ok {
			ids[r] = len(ids) + 1
		}
		nets[p] = ids[r]
	}
	return nets
}

// placeFeedback keeps the feedback loops of nodes beside them, see
// feedbackBands: on their rank, and before or after them along it, as
// the edges between them along the rank lead, see hier.Graph.Flat and
// leadFeedback
func (c *hierComponent) placeFeedback() {
	c.bands = c.feedbackBands()
	for _, band := range c.bands {
		u := c.hnode(band.node)
		group := hier.Nodes{u}
		for _, v := range band.nodes {
			h := c.hnode(v)
			group = append(group, h)
			// toward the node from before it, away from it after
			lead := [2]hier.ID{h.ID, u.ID}
			if !band.before[v] {
				lead = [2]hier.ID{u.ID, h.ID}
			}
			if c.flatLead == nil {
				c.flatLead = map[[2]hier.ID]bool{}
			}
			c.flatLead[lead] = true
		}
		c.graph.SameRank = append(c.graph.SameRank, group)
	}
}

// leadFeedback turns the edges along the rank between nodes and their
// feedback loops the way flatLead says, which orders the loop before or
// after the node, see placeFeedback, and orders the nodes of a loop on
// each side outward by their reach, see feedbackBand, with edges along
// the rank that aren't drawn where there are none
func (c *hierComponent) leadFeedback() {
	for _, band := range c.bands {
		for _, before := range []bool{false, true} {
			var side []*lnode
			for _, v := range band.nodes {
				if band.before[v] == before {
					side = append(side, v)
				}
			}
			for _, a := range side {
				for _, b := range side {
					c.leadOut(band.reach[a] < band.reach[b], c.hnode(a), c.hnode(b), before)
				}
			}
		}
	}
	for i, f := range c.graph.Flat {
		if c.flatLead[[2]hier.ID{f[1].ID, f[0].ID}] {
			c.graph.Flat[i] = [2]*hier.Node{f[1], f[0]}
		}
	}
}

// leadOut orders far further from the node of a feedback loop than near,
// when ok and they are on one rank: before it along the rank, or after,
// with an edge along the rank that isn't drawn when they have none
func (c *hierComponent) leadOut(ok bool, near, far *hier.Node, before bool) {
	if !ok || near.Rank != far.Rank {
		return
	}
	lead := [2]hier.ID{near.ID, far.ID}
	if before {
		lead = [2]hier.ID{far.ID, near.ID}
	}
	c.flatLead[lead] = true
	if slices.ContainsFunc(c.graph.Flat, func(f [2]*hier.Node) bool {
		return f[0] == near && f[1] == far || f[0] == far && f[1] == near
	}) {
		return
	}
	c.graph.Flat = append(c.graph.Flat, [2]*hier.Node{c.graph.Nodes[lead[0]], c.graph.Nodes[lead[1]]})
	if c.graph.Unseen == nil {
		c.graph.Unseen = map[[2]hier.ID]bool{}
	}
	c.graph.Unseen[lead] = true
}

// flatPortPath returns the path of an edge along a rank from p0 to p1,
// ends at ports on sides of its nodes, and which of its segments turn
// back in a channel, see ledge.turns; nil when an end is free. An end on
// the bottom leaves down into the channel below the rank and the edge
// comes back up there, one on the top likewise above, and ends on sides
// along the rank step out first: so an edge between a node and its
// feedback loop runs around the rank rather than through the nodes, see
// placeFeedback. Ends on the bottom and the top turn back up, or down,
// between the nodes; ends on sides facing each other across the gap
// between neighbors run across it.
func (c *hierComponent) flatPortPath(edge *ledge, p0, p1 Vector) (Path, []int8) {
	s0, s1 := fieldSide(edge.FromPort), fieldSide(edge.ToPort)
	if s0 == CompassAuto || s1 == CompassAuto || edge.loop() {
		return nil, nil
	}
	a, b := edge.From, edge.To
	pad := c.graphdef.EdgePadding
	step := func(p Vector, side Compass) Vector {
		switch side {
		case West:
			p.X -= pad
		case East:
			p.X += pad
		}
		return p
	}
	// between the nodes along the rank
	gap := (a.Right() + b.Left()) / 2
	if b.Center.X < a.Center.X {
		gap = (b.Right() + a.Left()) / 2
	}

	below := s0 == South || s1 == South
	above := s0 == North || s1 == North
	switch {
	case below && above:
		mid := Vector{gap, a.Center.Y}
		if s0 == South {
			return Path{p0, mid, p1}, []int8{1, -1}
		}
		return Path{p0, mid, p1}, []int8{-1, 1}
	case !below && !above:
		facing := s0 == East && s1 == West && a.Center.X < b.Center.X ||
			s0 == West && s1 == East && b.Center.X < a.Center.X
		if facing && posApart(c.hnode(a), c.hnode(b)) == 1 {
			return Path{p0, {gap, p0.Y}, {gap, p1.Y}, p1}, []int8{0, 0, 0}
		}
		below = true
	}

	turn := int8(-1)
	if below {
		turn = 1
	}
	path, turns := Path{p0}, []int8{}
	if q := step(p0, s0); q != p0 {
		path, turns = append(path, q), append(turns, 0)
	}
	turns = append(turns, turn)
	if q := step(p1, s1); q != p1 {
		path, turns = append(path, q), append(turns, 0)
	}
	return append(path, p1), turns
}
