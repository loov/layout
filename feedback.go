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
	idx := netIndex{byNode: map[*lnode][]int{}, byNet: map[int][]*lnode{}}
	for p, n := range nets {
		if !slices.Contains(idx.byNode[p.node], n) {
			idx.byNode[p.node] = append(idx.byNode[p.node], n)
		}
		if !slices.Contains(idx.byNet[n], p.node) {
			idx.byNet[n] = append(idx.byNet[n], p.node)
		}
	}
	for _, list := range idx.byNode {
		slices.Sort(list)
	}
	for _, list := range idx.byNet {
		slices.SortFunc(list, func(a, b *lnode) int { return cmp.Compare(c.nodes[a], c.nodes[b]) })
	}

	// the nets at the top and the bottom of each node, and where along
	// the node they are
	top, bottom := map[*lnode]*pinSide{}, map[*lnode]*pinSide{}
	add := func(sides map[*lnode]*pinSide, node *lnode, field string) {
		s := sides[node]
		if s == nil {
			s = &pinSide{at: map[int][]Length{}}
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
				add(top, end.node, end.field)
			case South:
				add(bottom, end.node, end.field)
			}
		}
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
		fromBottom := idx.reach(node, down.nets, up.nets)
		fromTop := idx.reach(node, up.nets, down.nets)
		band := feedbackBand{node: node, before: map[*lnode]bool{}, reach: map[*lnode]Length{}}
		for _, v := range c.graphdef.Nodes {
			b, okb := fromBottom[v]
			t, okt := fromTop[v]
			if !okb || !okt || b+t > feedbackReach+1 || taken[v] || v == node || pins[v] >= pins[node] {
				continue
			}
			band.nodes = append(band.nodes, v)
			band.before[v], band.reach[v] = feedbackSide(up, down, idx.byNode[v])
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

// netIndex holds the nets of each node and the nodes of each net, see
// pinNets
type netIndex struct {
	byNode map[*lnode][]int
	byNet  map[int][]*lnode
}

// reach returns how many nodes away from nets each node is, up to
// feedbackReach, not past node nor the nets in stop
func (idx netIndex) reach(node *lnode, from, stop []int) map[*lnode]int {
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
			for _, v := range idx.byNet[n] {
				if v == node {
					continue
				}
				if _, ok := dist[v]; ok {
					continue
				}
				dist[v] = d
				for _, m := range idx.byNode[v] {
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

// pinSide is the nets at the ports on the top or the bottom of a node,
// and where along the node those ports are, by net
type pinSide struct {
	nets []int
	at   map[int][]Length
}

// feedbackSide returns whether a loop node with nets goes before the node
// with ports up and down along the rank, and how far from that side of
// the node the ports it leads between go, see feedbackBand
func feedbackSide(up, down *pinSide, nets []int) (before bool, reach Length) {
	// the side of the ports on node that it leads between
	var sum, lo, hi Length
	var count int
	for _, s := range []*pinSide{up, down} {
		for _, n := range nets {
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
	before = count == 0 || sum <= 0
	// the side its wires pass fewer ports of node to, in the middle that
	// one the ports lead between
	if b, a := passedPorts(up, down, nets, true), passedPorts(up, down, nets, false); a != b {
		before = b < a
	}
	if before {
		return true, hi
	}
	return false, -lo // from the side after the node
}

// passedPorts counts the ports of a node with other nets than those of a
// loop node, nets, that the wires to its ports pass on their way before
// the node along the rank, or after it
func passedPorts(up, down *pinSide, nets []int, before bool) int {
	count := 0
	for _, s := range []*pinSide{up, down} {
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
					if band.reach[a] < band.reach[b] {
						c.leadOut(c.hnode(a), c.hnode(b), before)
					}
				}
			}
		}
	}
	for i, f := range c.graph.Flat {
		if c.flatLead[[2]hier.ID{f[1].ID, f[0].ID}] {
			pair := [2]hier.ID{f[0].ID, f[1].ID}
			if c.graph.Unseen[pair] {
				delete(c.graph.Unseen, pair)
				c.graph.Unseen[[2]hier.ID{f[1].ID, f[0].ID}] = true
			}
			c.graph.Flat[i] = [2]*hier.Node{f[1], f[0]}
		}
	}
}

// leadOut orders far further from the node of a feedback loop than near,
// when they are on one rank: before it along the rank, or after, with an
// edge along the rank that isn't drawn when they have none
func (c *hierComponent) leadOut(near, far *hier.Node, before bool) {
	if near.Rank != far.Rank {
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
// and which segments turn back in a channel, see ledge.turns. Both
// ends free gives nil. A bottom port leads below the rank and the edge
// comes back up there, one on the top likewise above, and ends on sides
// along the rank step out first: so an edge between a node and its
// feedback loop runs around the rank rather than through the nodes, see
// placeFeedback. Ends on the bottom and the top turn back up, or down,
// between the nodes; ends on sides facing each other across the gap
// between neighbors run across it.
func (c *hierComponent) flatPortPath(edge *ledge, lane, count int) (Path, []int8) {
	p0, p1 := edge.Path[0], edge.Path[len(edge.Path)-1]
	s0, s1 := fieldSide(edge.FromPort), fieldSide(edge.ToPort)
	if edge.loop() || s0 == CompassAuto && s1 == CompassAuto {
		return nil, nil
	}
	a, b := edge.From, edge.To
	pad := c.graphdef.EdgePadding
	adjacent := posApart(c.hnode(a), c.hnode(b)) == 1
	free := func(node, other *lnode, side Compass) (Vector, Compass) {
		facing := side == East && other.Center.X < node.Center.X || side == West && other.Center.X > node.Center.X
		if adjacent && facing {
			y := node.Center.Y + centeredOffset(lane, count, min(c.laneSpacing(), 2*node.Radius.Y/Length(count+1)))
			p := node.sideAt(y, other.Center.X)
			return p, boxSide(node, p)
		}
		bottom := side != North
		// A wider turn needs the outer end of the destination too.
		k := count - lane - 1
		if sideways(side) && node.Center.X < other.Center.X {
			k = lane
		}
		x := node.Center.X + centeredOffset(k, count, min(c.graphdef.trackSpace(), 2*node.Radius.X/Length(count+1)))
		p := node.outlineAt(x, bottom)
		if bottom {
			return p, South
		}
		return p, North
	}
	if edge.freeStart() {
		p0, s0 = free(a, b, s1)
	} else if s0 == CompassAuto {
		s0 = boxSide(a, p0)
	}
	if edge.freeEnd() {
		p1, s1 = free(b, a, s0)
	} else if s1 == CompassAuto {
		s1 = boxSide(b, p1)
	}
	step := func(p Vector, side Compass) Vector {
		if sideways(side) {
			k := count - lane - 1
			if s0 == North || s1 == North {
				k = lane
			}
			p.X += sideStep(side, k, pad, c.graphdef.trackSpace())
		}
		return p
	}
	left, right := a, b
	if b.Center.X < a.Center.X {
		left, right = b, a
	}
	// For opposite fixed sides the vertical run needs a gap between
	// neighbors even when the edge spans several nodes.
	limit := right.Left()
	if !adjacent {
		h := c.hnode(left)
		for _, n := range c.graph.ByRank[h.Rank][h.Pos+1:] {
			if near := c.reverse[n.ID]; near != nil {
				limit = near.Left()
				break
			}
		}
	}
	gap := left.Right() + (limit-left.Right())*Length(lane+1)/Length(count+1)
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
		if facing && adjacent {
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
