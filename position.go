package layout

import (
	"fmt"
	"math"

	"github.com/loov/layout/internal/hier"
)

// reserveEnds widens nodes for their edge ends, which need room on each
// side of a node: packed ends an edge padding apart, from an edge padding
// in; for text, a cell each; otherwise endSpacing apart, as spreadEnds
// spreads them, so that a node with many edges has a side long enough
// for them all (Rüegg et al., "Size- and Port-Aware Horizontal Node
// Coordinate Assignment", 2015)
func (c *hierComponent) reserveEnds() {
	step := endSpacing / 2
	switch {
	case c.pack:
		step = c.graphdef.EdgePadding / 2
	case c.graphdef.ForText:
		step = c.graphdef.cellWidth() / 2
	}
	ends := map[*lnode][2]int{} // above and below, by rank
	// merged ends take one end a group
	type slot struct {
		node  *lnode
		below bool
		group int
	}
	counted := map[slot]bool{}
	count := func(tally map[*lnode][2]int, node *lnode, below bool, group int) {
		k := slot{node, below, group}
		if group != 0 && counted[k] {
			return
		}
		counted[k] = true
		// above, or before, at 0 and below, or after, at 1
		e := tally[node]
		if below {
			e[1]++
		} else {
			e[0]++
		}
		tally[node] = e
	}

	// sideways in text, flat edges leave along the top and bottom of
	// the drawing, which are the sides of the frame here; they need a
	// cell each across the frame, as ends between ranks do along it
	flat := map[*lnode][2]int{} // before and after along the rank
	for _, edge := range c.graphdef.Edges {
		from, to := c.hends(edge)
		// in text, ends at ports, and of loops, need a cell each on
		// their side too
		for i, end := range []struct {
			node *lnode
			port Compass
		}{{edge.From, edge.FromPort}, {edge.To, edge.ToPort}} {
			if !c.graphdef.ForText {
				break
			}
			port := end.port // in the rank frame already, see hierarchical
			if edge.loop() && port == CompassAuto {
				port = East // see loopPath
			}
			group := c.graphdef.merged[edge][i]
			switch fieldSide(port) {
			case North:
				count(ends, end.node, false, group)
			case South:
				count(ends, end.node, true, group)
			case West:
				count(flat, end.node, false, group)
			case East:
				count(flat, end.node, true, group)
			}
		}
		if from.Rank == to.Rank {
			if c.graphdef.ForText && c.pack && !edge.loop() {
				count(flat, edge.From, from.Pos < to.Pos, c.graphdef.mergeGroup(edge, true))
				count(flat, edge.To, to.Pos < from.Pos, c.graphdef.mergeGroup(edge, false))
			}
			continue // loops and flat edges leave sideways
		}
		below := from.Rank < to.Rank
		if edge.FromPort == CompassAuto {
			count(ends, edge.From, below, c.graphdef.mergeGroup(edge, true))
		}
		if edge.ToPort == CompassAuto {
			count(ends, edge.To, !below, c.graphdef.mergeGroup(edge, false))
		}
	}

	for node, e := range flat {
		if node.Shape == PointShape {
			continue
		}

		// a line each across the frame, a column sideways
		node.reserveHalfHeight(Length(max(e[0], e[1])+1) * c.graphdef.cell().Y / 2)
	}

	for node, e := range ends {
		if node.Shape == PointShape || len(node.Ports) > 0 {
			continue // edges meet at the dot; ports stay where they are
		}
		grow := Length(max(e[0], e[1])+1)*step + outlines(node) - node.Radius.X
		if !c.pack && !c.graphdef.ForText {
			// at most twice as wide: past that ends crowd rather
			// than the node dwarf its neighbors; packed ends and text
			// need their room to draw
			grow = min(grow, node.Radius.X)
		}
		if grow <= 0 {
			continue
		}
		pad := Vector{X: grow}
		if node.Shape == Circle || node.Shape == Square {
			pad.Y = grow
		}
		node.Radius = node.Radius.Add(pad)
		node.pad = node.pad.Add(pad)
	}
}

// reserveLanes numbers the lanes of each route once for sizing and
// routing. Edges of a net to the same port take one lane together.
func (c *hierComponent) reserveLanes() {
	type end struct {
		star  int
		to    *lnode
		field string
		port  Compass
	}
	shared := map[end]int{}
	c.laneCount = make(map[*hier.Edge]int, len(c.graphdef.Edges))
	for _, edge := range c.graphdef.Edges {
		if edge.loop() {
			continue
		}
		e, _ := c.hierEdge(edge)
		if e == nil {
			continue
		}
		edge.lane = c.laneCount[e]
		if star := c.graphdef.stars[edge]; star != 0 {
			key := end{star, edge.To, edge.ToField, edge.ToPort}
			if lane, ok := shared[key]; ok {
				edge.lane = lane
				continue
			}
			shared[key] = edge.lane
		}
		c.laneCount[e]++
	}

	spacing := c.laneSpacing()
	for e, n := range c.laneCount {
		if n < 2 || !e.Flat {
			continue
		}
		for _, id := range []hier.ID{e.From.ID, e.To.ID} {
			node := c.reverse[id]
			if node.Shape == PointShape {
				continue
			}
			need := Length(n+1)*spacing/2 + outlines(node)
			if c.graphdef.ForText {
				need += spacing / 2 // a cell to spare, which rounding can take
				if c.graphdef.RankDir.Sideways() && node.Shape == Octagon {
					need += spacing // past the slanted corners on the top and bottom
				}
			}
			node.reserveHalfHeight(need)
		}
	}
}

// laneSpacing is how far apart edges along a rank between the same nodes
// run, side by side across the rank
func (c *hierComponent) laneSpacing() Length {
	if !c.graphdef.ForText {
		return 2 * c.graphdef.EdgePadding
	}
	return c.graphdef.cell().Y // a line apart, a column sideways
}

// reserveFlatLabels makes room for the label of an edge between neighbors
// on a rank: between them, on the right of the left one as for loops, and
// beside the edge within the rank, which it may be taller than, see
// placeFlatLabels
func (c *hierComponent) reserveFlatLabels() {
	for _, edge := range c.graphdef.Edges {
		from, to := c.hends(edge)
		if edge.Label == "" || edge.loop() || !besideOnRank(from, to) {
			continue
		}
		left := edge.From
		if to.Pos < from.Pos {
			left = edge.To
		}

		// neighbors are already two node paddings apart
		c.loopExtra[left] += max(0, 2*(edge.LabelRadius.X+c.graphdef.EdgePadding-c.graphdef.NodePadding))
		below := c.graphdef.EdgePadding + 2*edge.LabelRadius.Y
		c.flatBelow[edge.From] = max(c.flatBelow[edge.From], below)
		c.flatBelow[edge.To] = max(c.flatBelow[edge.To], below)
	}
}

// sizeNodes assigns the sizes of the hierarchical nodes
func (c *hierComponent) sizeNodes() {
	defer c.widenParallel()
	for id, node := range c.graph.Nodes {
		if node.Virtual {
			node.Radius.X = float32(c.graphdef.EdgePadding)
			if c.graphdef.Splines == SplinesOrtho && !c.graphdef.ForText {
				// edges running down side by side a track apart
				node.Radius.X = float32(c.graphdef.trackSpace() / 2)
			}
			node.Radius.Y = float32(c.graphdef.EdgePadding)
			if edges, ok := c.labelNode[node]; ok {
				var width, height Length
				for _, edge := range edges {
					width = max(width, edge.LabelRadius.X)
					height += edge.LabelRadius.Y
				}
				node.Radius.X += float32(width + c.graphdef.EdgePadding)
				node.Radius.Y = float32(height + c.graphdef.EdgePadding)
				// the edge passes on one side, the labels stack on the
				// other, see labelSide
				node.Anchor = -labelSide(c.graphdef.RankDir) * (node.Radius.X - float32(c.graphdef.EdgePadding))
				node.Carrier = true
			}
			continue
		}

		nodedef := c.reverse[hier.ID(id)]
		node.Radius.X = float32(nodedef.Radius.X + c.graphdef.NodePadding)
		// room for loops on the right, and the left with ports: the box
		// grows by both, and the node sits left of the box center by the
		// difference, where its edges line up with the neighbors
		node.Radius.X += float32((c.loopExtra[nodedef] + c.loopLeft[nodedef]) / 2)
		node.Anchor = float32(c.loopShift(nodedef) + c.packed(nodedef))
		if c.pack && nodedef.Shape != PointShape {
			// see the slots of packed ends in orthoEdges
			node.EndRoom = float32(2 * (nodedef.Radius.X - min(c.graphdef.EdgePadding, nodedef.Radius.X)))
		}
		node.Radius.Y = float32(max(nodedef.Radius.Y, c.flatBelow[nodedef]) + c.graphdef.RowPadding)
	}
}

// widenParallel leaves room for the offsets assignPaths gives each lane.
func (c *hierComponent) widenParallel() {
	for e, n := range c.laneCount {
		if n > 1 {
			for _, v := range e.Chain {
				v.Radius.X += float32(Length(n-1) * c.graphdef.EdgePadding)
			}
		}
	}
}

// reserveClusterLabels reserves room for the cluster box lines and the
// label strip by making the cluster's first and last border nodes taller
// than their ranks; outer clusters first so nested boxes stack
func (c *hierComponent) reserveClusterLabels() {
	// half returns the largest half height of the nodes on rank
	half := func(rank int) float32 {
		h := float32(0)
		for _, node := range c.graph.ByRank[rank] {
			h = max(h, node.Radius.Y)
		}
		return h
	}
	grow := func(borders []*hier.Node, rank int, extra float32) {
		h := half(rank)
		for _, node := range borders {
			node.Radius.Y = h + extra
		}
	}

	// span returns how far the box of a cluster will reach along the
	// ranks: ranks are stacked their half heights apart, and the box spans
	// its members, see the cluster boxes below
	span := func(clusterdef *lcluster, cluster *hier.Cluster) Length {
		center := map[int]float32{cluster.MinRank: 0}
		for rank := cluster.MinRank + 1; rank <= cluster.MaxRank; rank++ {
			center[rank] = center[rank-1] + half(rank-1) + half(rank)
		}
		top, bottom := float32(math.Inf(1)), float32(math.Inf(-1))
		for _, nodedef := range clusterdef.Nodes {
			rank := c.hnode(nodedef).Rank
			top = min(top, center[rank]-float32(nodedef.Radius.Y))
			bottom = max(bottom, center[rank]+float32(nodedef.Radius.Y))
		}
		return Length(bottom-top) + c.graphdef.RowPadding
	}

	for _, clusterdef := range c.graphdef.Clusters {
		cluster := c.clusters[clusterdef]
		pad := float32(c.graphdef.RowPadding / 2)
		top, bottom := pad, pad
		if c.graphdef.RankDir == BottomToTop {
			bottom += float32(c.labelRow(clusterdef))
		} else {
			top += float32(c.labelRow(clusterdef))
		}
		if clusterdef.Label != "" && !c.graphdef.RankDir.Sideways() {
			// The finished box keeps only half of each border radius.
			border := (cluster.Left[0].Radius.X + cluster.Right[0].Radius.X) / 2
			cluster.MinWidth = float32(c.graphdef.labelSpan(clusterdef.Label)) + border
		}
		if clusterdef.Label != "" && c.graphdef.RankDir.Sideways() {
			if !c.graphdef.ForText {
				// In the rank frame the left border becomes the top. The
				// first member leaves one and a half border radii plus padding.
				height := c.graphdef.ClusterLabelSize(clusterdef.Label).Y
				for _, left := range cluster.Left {
					left.Radius.X = max(left.Radius.X, float32((height-c.graphdef.NodePadding)/1.5))
				}
			}
			// the label runs along the ranks: the box reaches as far on
			// both sides, into the ranks next to it where they leave room,
			// see clearClusterLabels
			if short := float32(max(0, c.graphdef.labelSpan(clusterdef.Label)-span(clusterdef, cluster))) / 2; short > 0 {
				if c.labelReach == nil {
					c.labelReach = map[*hier.Cluster]float32{}
				}
				c.labelReach[cluster] = short
			}
		}
		last := len(cluster.Left) - 1
		grow([]*hier.Node{cluster.Left[0], cluster.Right[0]}, cluster.MinRank, top)
		grow([]*hier.Node{cluster.Left[last], cluster.Right[last]}, cluster.MaxRank, bottom)
	}
}

// position positions the nodes in their ranks
func (c *hierComponent) position() error {
	c.align = map[Align]hier.Align{AlignBalanced: hier.Balanced, AlignLeft: hier.Left, AlignRight: hier.Right}[c.opts.Align]
	if c.pack && !c.graphdef.MergeEdges {
		// see the slots of packed ends in orthoEdges; merged ends share one
		c.graph.EndGap = float32(c.graphdef.EdgePadding)
		if c.graphdef.Splines == SplinesOrtho && !c.graphdef.ForText {
			c.graph.EndGap = float32(c.graphdef.trackSpace())
		}
	}
	c.graph.AlignPorts = c.graphdef.Splines == SplinesOrtho && !c.graphdef.ForText
	if c.graphdef.ForText && c.graphdef.MergeEdges {
		// a cell between the fans of different nodes, as merged edges
		// center a node's children on it
		c.graph.FamilyGap = float32(c.graphdef.cell().X)
	}
	if c.graphdef.ForText {
		// a row or column for the run of an edge along a rank, and one for
		// its arrowhead, beyond the padding of the nodes
		c.graph.FlatGap = float32(2 * c.graphdef.cell().X)
	}
	if c.graphdef.Splines == SplinesOrtho || c.graphdef.ForText {
		c.reserveSides()
	}
	c.graph.Ortho, c.graph.CenterFans = c.graphdef.Splines == SplinesOrtho, c.graphdef.MergeEdges
	if !c.graph.FitsPositions() {
		return fmt.Errorf("rank too wide for positioning")
	}
	hier.Position(c.graph, c.align)
	c.clearClusterLabels()
	if c.graphdef.Splines != SplinesOrtho && !c.graphdef.ForText {
		c.steepenRanks()
	}
	return nil
}

// reserveSides keeps nodes with ends at ports on the sides along the rank
// further from their neighbors, for the tracks the ends step out on: a
// row or column each in text and one more beside the next node, a track
// each otherwise, see stepOut. Ends on the top or bottom facing away from
// the other end go around the node, on a side positioning decides, see
// aroundNode, so they take a track on both.
func (c *hierComponent) reserveSides() {
	type pin struct {
		node  *lnode
		field string
		port  Compass
	}
	ends := map[hier.ID][2]int{}
	seen := map[pin]bool{}
	for _, edge := range c.graphdef.Edges {
		if edge.loop() {
			continue // loops have room of their own, see loopShift
		}
		from, to := c.hnode(edge.From).Rank, c.hnode(edge.To).Rank
		for _, end := range []struct {
			node  *lnode
			field string
			port  Compass
			ahead int // how the other end's rank lies from this one's
		}{{edge.From, edge.FromField, edge.FromPort, to - from}, {edge.To, edge.ToField, edge.ToPort, from - to}} {
			side := fieldSide(end.port)
			if side == CompassAuto || side == North && end.ahead <= 0 || side == South && end.ahead >= 0 {
				continue
			}
			// outside text the ends at a pin share a track
			if k := (pin{end.node, end.field, end.port}); !c.graphdef.ForText {
				if seen[k] {
					continue
				}
				seen[k] = true
			}
			id := c.nodes[end.node]
			e := ends[id]
			switch side {
			case West:
				e[0]++
			case East:
				e[1]++
			case North, South:
				e[0]++
				e[1]++
			}
			ends[id] = e
		}
	}

	for id, e := range ends {
		room := [2]float32{}
		for side, n := range e {
			switch {
			case n == 0:
			case c.graphdef.ForText:
				room[side] = float32(n+1) * float32(c.graphdef.cell().X)
			default:
				// the tracks past the node padding, which the first
				// takes, and the run around the node, see aroundNode
				room[side] = float32(Length(n) * c.graphdef.trackSpace())
			}
		}
		if room != [2]float32{} {
			if c.graph.Room == nil {
				c.graph.Room = map[hier.ID][2]float32{}
			}
			c.graph.Room[id] = room
		}
	}
}

// steepenRanks moves ranks apart where the edges between them run too
// flat to tell apart where they fan out of a node, as a taller box would
// space them: every edge between neighboring ranks rises at least tan 25°
// over its run, but no rank moves more than two lines further, which
// keeps wide fans from stretching the drawing, or eight where edges
// cross between the ranks, to cross at crossAngle (shallow angles between
// edges are hard to tell apart, see Huang et al., "Effects of Crossing
// Angles", 2008)
func (c *hierComponent) steepenRanks() {
	const steepness = 0.47
	most := float32(2 * c.graphdef.LineHeight)
	crossMost := float32(8 * c.graphdef.LineHeight)
	// hierarchical rows reach their padding; the gap is between boxes
	half := func(node *hier.Node) float32 {
		if node.Virtual {
			return 0
		}
		return float32(c.reverse[node.ID].Radius.Y)
	}
	type segment struct{ from, dx, gap float32 }
	var segments []segment
	shift := float32(0)
	for r := 1; r < len(c.graph.ByRank); r++ {
		need := float32(0)
		segments = segments[:0]
		for _, v := range c.graph.ByRank[r] {
			v.Center.Y += shift
			for _, u := range v.In {
				gap := (v.Center.Y - half(v)) - (u.Center.Y + half(u))
				dx := v.Center.X + v.Anchor - u.Center.X - u.Anchor
				// float32 rounds the product, blocking FMA fusion on arm64
				need = max(need, float32(steepness*max(dx, -dx))-gap)
				segments = append(segments, segment{u.Center.X + u.Anchor, dx, gap})
			}
		}
		need = min(need, most)
		// every pair of segments; a sweep over the rank order if wide
		// ranks make this slow
		for i, a := range segments {
			for _, b := range segments[i+1:] {
				if (a.from-b.from)*(a.from+a.dx-b.from-b.dx) < 0 {
					need = max(need, steeperCrossing(a.dx, a.gap, b.dx, b.gap, need, crossMost))
				}
			}
		}
		shift += need
		for _, v := range c.graph.ByRank[r] {
			v.Center.Y += need
		}
	}
}

// crossAngle is the angle under which crossings read as shallow, see
// Huang et al., "Larger crossing angles make graphs easier to read", 2014
const crossAngle = 30 * math.Pi / 180

// steeperCrossing returns how much further apart, between lo and hi, two
// ranks move for segments running dx sideways over gap to cross at
// crossAngle, or lo when no such move makes them
func steeperCrossing(adx, agap, bdx, bgap, lo, hi float32) float32 {
	angle := func(extra float32) float64 {
		d := math.Abs(math.Atan2(float64(adx), float64(agap+extra)) - math.Atan2(float64(bdx), float64(bgap+extra)))
		return min(d, math.Pi-d)
	}
	if angle(lo) >= crossAngle {
		return lo
	}
	// the angle grows as the ranks move apart until the segments turn
	// alike, past a right angle or towards parallel, and then shrinks
	a, b := lo, hi
	for b-a > 0.5 {
		m1, m2 := a+(b-a)/3, b-(b-a)/3
		if angle(m1) < angle(m2) {
			a = m1
		} else {
			b = m2
		}
	}
	hi = b
	if angle(hi) < crossAngle {
		return lo
	}
	for range 16 {
		mid := (lo + hi) / 2
		if angle(mid) >= crossAngle {
			hi = mid
		} else {
			lo = mid
		}
	}
	return hi
}

// clearClusterLabels moves ranks apart where the box of a cluster, reaching
// past its first and last ranks for its label, would cover what lies in
// the ranks beside it: nodes, edges not leading into it and other
// clusters. Elsewhere the ranks stay as close as positioning put them.
func (c *hierComponent) clearClusterLabels() {
	if len(c.labelReach) == 0 {
		return
	}
	pad := float32(c.graphdef.RowPadding / 2)

	within := func(k, cluster *hier.Cluster) bool {
		for ; k != nil; k = k.Parent {
			if k == cluster {
				return true
			}
		}
		return false
	}
	// a box is an extent along the ranks and across them, and what it
	// belongs to: a node, the chain of an edge, or a cluster
	type box struct {
		lo, hi   float32 // across the ranks
		first    int     // the rank its top is relative to
		last     int     // the rank its bottom is relative to
		up, down float32 // reach above the center of first, below last
		node     *hier.Node
		cluster  *hier.Cluster
	}
	var boxes []box
	for _, node := range c.graph.Nodes {
		if node.IsBorder() {
			continue
		}
		boxes = append(boxes, box{lo: node.Center.X - node.Radius.X, hi: node.Center.X + node.Radius.X,
			first: node.Rank, last: node.Rank, up: node.Radius.Y, down: node.Radius.Y, node: node})
	}
	for _, cluster := range c.graph.Clusters {
		b := box{lo: float32(math.Inf(1)), hi: float32(math.Inf(-1)), first: cluster.MinRank, last: cluster.MaxRank, cluster: cluster}
		for i := range cluster.Left {
			b.lo = min(b.lo, cluster.Left[i].Center.X-cluster.Left[i].Radius.X/2)
			b.hi = max(b.hi, cluster.Right[i].Center.X+cluster.Right[i].Radius.X/2)
		}
		reach := c.labelReach[cluster]
		b.up = cluster.Left[0].Radius.Y + reach
		b.down = cluster.Left[len(cluster.Left)-1].Radius.Y + reach
		boxes = append(boxes, b)
	}
	// related boxes may overlap: a cluster and what is inside it, or
	// the edges leading into it
	related := func(a, b box) bool {
		if a.cluster == nil {
			a, b = b, a
		}
		if b.cluster != nil {
			return within(a.cluster, b.cluster) || within(b.cluster, a.cluster)
		}
		ends := []*hier.Node{b.node}
		if b.node.Virtual {
			first := b.node
			for first.Virtual && len(first.In) > 0 {
				first = first.In[0]
			}
			ends = []*hier.Node{first, b.node.ChainEnd()}
		}
		for _, end := range ends {
			if within(end.Cluster, a.cluster) {
				return true
			}
		}
		return false
	}

	ys := make([]float32, len(c.graph.ByRank))
	for r, nodes := range c.graph.ByRank {
		if len(nodes) > 0 {
			ys[r] = nodes[0].Center.Y
		}
	}
	apart := func(a, b box) bool { return a.hi+pad <= b.lo || b.hi+pad <= a.lo || related(a, b) }

	// a cluster reaches for its label to the side with room, rather than
	// as far both ways: how far it reaches past its first rank, t of the
	// whole 2*reach, costs what that moves the ranks apart
	c.labelUp = map[*hier.Cluster]float32{}
	for i, b := range boxes {
		reach := c.labelReach[b.cluster]
		if reach == 0 {
			continue
		}
		above, below := float32(math.Inf(-1)), float32(math.Inf(-1))
		edge0, edge1 := ys[b.first]-b.up+reach, ys[b.last]+b.down-reach // without the reach
		for _, a := range boxes {
			switch {
			case apart(a, b):
			case a.last < b.first:
				above = max(above, ys[a.last]+a.down+pad-edge0)
			case a.first > b.last:
				below = max(below, edge1+pad-(ys[a.first]-a.up))
			}
		}
		cost := func(t float32) float32 { return max(0, above+t) + max(0, below+2*reach-t) }
		best := reach
		for _, t := range []float32{0, 2 * reach, min(max(-above, 0), 2*reach), min(max(2*reach+below, 0), 2*reach)} {
			if cost(t) < cost(best) {
				best = t
			}
		}
		boxes[i].up, boxes[i].down = b.up-reach+best, b.down+reach-best
		c.labelUp[b.cluster] = best / (2 * reach)
	}

	// rank by rank, what starts there keeps below what ended before it,
	// where either is a cluster that reaches out for its label
	shift := float32(0)
	for r := range ys {
		ys[r] += shift
		need := float32(0)
		for _, b := range boxes {
			if b.first != r {
				continue
			}
			for _, a := range boxes {
				if a.last >= r || c.labelReach[a.cluster] == 0 && c.labelReach[b.cluster] == 0 || apart(a, b) {
					continue
				}
				need = max(need, ys[a.last]+a.down+pad-(ys[r]-b.up))
			}
		}
		ys[r] += need
		shift += need
		for _, node := range c.graph.ByRank[r] {
			node.Center.Y = ys[r]
		}
	}
}
