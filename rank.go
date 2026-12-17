package layout

import (
	"fmt"
	"slices"

	"github.com/loov/layout/internal/hier"
)

// build constructs the hierarchical graph with its rank constraints
func (c *hierComponent) build() {
	c.graph = &hier.Graph{}
	for _, nodedef := range c.graphdef.Nodes {
		node := c.graph.AddNode()
		c.nodes[nodedef] = node.ID
		c.reverse[node.ID] = nodedef
		node.Label = nodedef.ID
	}

	// Rank each node pair once, with the sum of the weights and longest
	// minimum length. Keep distinct port pairs for unmergeReversed.
	type ends struct {
		from, to           *lnode
		fromField, toField string
		fromPort, toPort   Compass
	}
	seen := map[ends]int{} // the parallel edge of the first with those ends
	c.weights = map[[2]hier.ID][]float64{}
	// Crossing costs multiply edge weights. Scale unusually large weights
	// together so that even the square of their sum fits in float32.
	scale := 1.0
	for _, edge := range c.graphdef.Edges {
		scale = max(scale, edge.Weight/(1e18/float64(len(c.graphdef.Edges))))
	}
	drawn := map[[2]hier.ID]bool{}
	for _, edge := range c.graphdef.Edges {
		from, to := c.hends(edge)
		pair := [2]hier.ID{from.ID, to.ID}
		if edge.Invisible && !drawn[pair] {
			if c.graph.Unseen == nil {
				c.graph.Unseen = map[[2]hier.ID]bool{}
			}
			c.graph.Unseen[pair] = true
		} else {
			drawn[pair] = true
			delete(c.graph.Unseen, pair)
		}
		if len(c.weights[pair]) == 0 {
			c.graph.AddEdge(from, to)
		}
		c.graph.SetMinLen(from, to, max(int32(edge.MinLen), c.graph.MinLen(from, to)))

		k := ends{edge.From, edge.To, edge.FromField, edge.ToField, edge.FromPort, edge.ToPort}
		if _, ok := seen[k]; !ok {
			seen[k] = len(c.weights[pair])
			c.weights[pair] = append(c.weights[pair], 0)
		}
		c.parallel[edge] = seen[k]
		c.weights[pair][seen[k]] += edge.Weight / scale
	}

	for pair, weights := range c.weights {
		var w float64
		for _, part := range weights {
			w += part
		}
		c.graph.SetWeight(c.graph.Nodes[pair[0]], c.graph.Nodes[pair[1]], float32(w))
	}

	// edges whose ends are pinned to the sides facing back up the ranks
	// run up them, see sidePull
	pull := map[[2]hier.ID]int{}
	for _, edge := range c.graphdef.Edges {
		if p := edge.sidePull(); p != 0 && !edge.loop() {
			from, to := c.hends(edge)
			pull[[2]hier.ID{from.ID, to.ID}] += p
		}
	}
	for pair, p := range pull {
		if p < 0 {
			if c.graph.Backward == nil {
				c.graph.Backward = map[[2]hier.ID]bool{}
			}
			c.graph.Backward[pair] = true
		}
	}

	if c.graphdef.Splines == SplinesOrtho {
		c.placeFeedback()
	}

	for _, nodedef := range c.graphdef.MinRank {
		c.graph.MinRank.Append(c.hnode(nodedef))
	}
	for _, nodedef := range c.graphdef.MaxRank {
		c.graph.MaxRank.Append(c.hnode(nodedef))
	}
	for _, group := range c.graphdef.SameRank {
		var members hier.Nodes
		for _, nodedef := range group {
			members = append(members, c.hnode(nodedef))
		}
		c.graph.SameRank = append(c.graph.SameRank, members)
	}
	c.hangBefore()
}

// hangBefore ranks a part that hangs from a net, see hangingPort, before
// the node that doesn't turn that the net leads to from the node its edge
// comes from, when that one doesn't turn either: the part hangs off the
// wire between them, as a pull-up off the line from a net label to a
// chip, rather than a rank past the label, among the wires that leave
// the chip. The edges that keep it there only rank, see rank.
func (c *hierComponent) hangBefore() {
	leads := map[*lnode]map[string]*lnode{}
	fields := map[*lnode][]string{} // see hangingPort
	for _, edge := range c.graphdef.Edges {
		if edge.loop() || edge.Invisible {
			continue
		}
		fields[edge.From] = append(fields[edge.From], edge.FromField)
		fields[edge.To] = append(fields[edge.To], edge.ToField)
		if netEdge(&edge.Edge) && edge.To.Turns == 0 && edge.ToField != "" {
			if leads[edge.From] == nil {
				leads[edge.From] = map[string]*lnode{}
			}
			leads[edge.From][edge.Net] = edge.To
		}
	}
	for _, edge := range c.graphdef.Edges {
		to := leads[edge.From][edge.Net]
		if !netEdge(&edge.Edge) || edge.From.Turns != 0 || edge.To.Turns == 0 || to == nil {
			continue
		}
		if hangingPort(&c.graphdef.Graph, edge.To.def, fields[edge.To]) == "" {
			continue
		}
		c.hangs = append(c.hangs, [2]*hier.Node{c.hnode(edge.To), c.hnode(to)})
	}
}

// rank removes cycles, assigns nodes to ranks and adds virtual nodes
// along the edges that cross ranks
func (c *hierComponent) rank() error {
	// parts that hang rank before a node, see hangBefore, by edges that
	// cost nothing and go after ranking
	c.hangs = slices.DeleteFunc(c.hangs, func(h [2]*hier.Node) bool {
		return slices.Contains(h[0].Out, h[1]) || slices.Contains(h[1].Out, h[0])
	})
	for _, h := range c.hangs {
		c.graph.AddWeightedEdge(h[0], h[1], 0)
	}

	// remove cycles
	hier.Decycle(c.graph)

	// assign nodes to ranks
	hier.RankWith(c.graph, !c.opts.NoRankBalance)
	for _, h := range c.hangs {
		for _, e := range [][2]*hier.Node{h, {h[1], h[0]}} {
			if slices.Contains(e[0].Out, e[1]) {
				e[0].Out.Remove(e[1])
				e[1].In.Remove(e[0])
				c.graph.SetWeight(e[0], e[1], 1)
			}
		}
	}
	c.leadFeedback()

	// Labels hang on virtual nodes. Parallel edges at fields also need
	// distinct chains to keep their offsets in hier.Graph.Ports.
	if slices.ContainsFunc(c.graphdef.Edges, func(edge *ledge) bool {
		if edge.Label != "" && !edge.loop() {
			return true
		}
		if edge.FromField == "" && edge.ToField == "" {
			return false
		}
		from, to := c.hends(edge)
		return max(from.Rank, to.Rank)-min(from.Rank, to.Rank) == 1 && c.routeCount(from, to) > 1
	}) {
		hier.DoubleRanks(c.graph)
	}

	for _, edge := range c.graphdef.Edges {
		edge.flat = c.hnode(edge.From).Rank == c.hnode(edge.To).Rank
	}

	c.unmergeReversed()

	// Every intervening rank costs a node on each separate route.
	// Count after doubling for labels and splitting reversed routes.
	const maxVirtuals = 1_000_000
	remaining := maxVirtuals
	for _, src := range c.graph.Nodes {
		for _, dst := range src.Out {
			remaining -= max(0, dst.Rank-src.Rank-1)
			if remaining < 0 {
				return fmt.Errorf("component needs more than %d virtual nodes", maxVirtuals)
			}
		}
	}
	// create virtual nodes
	hier.AddVirtuals(c.graph)
	hier.TraceEdges(c.graph)

	// A virtual chain gives each route its own node pairs, so the
	// stronger routes can now pull harder on the ordering.
	for pair, weights := range c.weights {
		from, to := c.graph.Nodes[pair[0]], c.graph.Nodes[pair[1]]
		if c.routeCount(from, to) < 2 {
			continue
		}
		base := 0
		if from.Rank > to.Rank {
			base = len(c.weights[[2]hier.ID{to.ID, from.ID}])
		}
		for i, w := range weights {
			e, _ := c.graph.EdgeBetween(from, to, base+i)
			if e == nil || len(e.Chain) == 0 {
				continue
			}
			prev := e.From
			for _, v := range e.Chain {
				c.graph.SetWeight(prev, v, float32(w))
				prev = v
			}
			c.graph.SetWeight(prev, e.To, float32(w))
		}
	}
	return nil
}

// routeCount counts distinct routes in both directions.
func (c *hierComponent) routeCount(src, dst *hier.Node) int {
	return len(c.weights[[2]hier.ID{src.ID, dst.ID}]) + len(c.weights[[2]hier.ID{dst.ID, src.ID}])
}

// unmergeReversed gives the edges that decycling merged back their own
// chains: an edge reversed to break a cycle merges into the edges the
// other way between its nodes, but it starts and ends elsewhere on them,
// at its own fields, so it runs and is ordered on its own; parallel edges
// to different fields likewise. The reversed come after the others, see
// hierEdge.
func (c *hierComponent) unmergeReversed() {
	for _, flat := range c.graph.Flat {
		for n := c.routeCount(flat[0], flat[1]); n > 1; n-- {
			c.graph.Flat = append(c.graph.Flat, flat)
		}
	}
	for _, src := range c.graph.Nodes {
		for _, dst := range src.Out {
			want := c.routeCount(src, dst)
			if want < 2 {
				continue
			}
			// Parallel chains share one weight in hier.Graph.
			c.graph.SetWeight(src, dst, c.graph.Weight(src, dst)/float32(want))
			for have := 1; have < want; have++ {
				c.graph.AddEdge(src, dst)
			}
		}
	}
}

// hnode returns the hierarchical node of node
func (c *hierComponent) hnode(node *lnode) *hier.Node { return c.graph.Nodes[c.nodes[node]] }

// hends returns the hierarchical nodes at the ends of edge
func (c *hierComponent) hends(edge *ledge) (from, to *hier.Node) {
	return c.hnode(edge.From), c.hnode(edge.To)
}

// besideOnRank reports whether a and b are next to each other on a rank
func besideOnRank(a, b *hier.Node) bool {
	return a.Rank == b.Rank && posApart(a, b) == 1
}

// posApart returns how many places apart a and b are on their ranks
func posApart(a, b *hier.Node) int {
	return max(a.Pos-b.Pos, b.Pos-a.Pos)
}

// hierEdge returns the hierarchical edge that edge runs as, and whether
// it runs backward, see hier.Graph.EdgeBetween
func (c *hierComponent) hierEdge(edge *ledge) (*hier.Edge, bool) {
	from, to := c.hends(edge)
	e, reversed := c.graph.EdgeBetween(from, to, c.parallel[edge])
	if reversed {
		// after the edges that run the other way, see unmergeReversed
		e, _ = c.graph.EdgeBetween(from, to, len(c.weights[[2]hier.ID{to.ID, from.ID}])+c.parallel[edge])
	}
	return e, reversed
}

// addClusters adds the borders of the clusters
func (c *hierComponent) addClusters() {
	for _, clusterdef := range c.graphdef.Clusters {
		cluster := &hier.Cluster{}
		for _, nodedef := range clusterdef.Nodes {
			cluster.Members.Append(c.hnode(nodedef))
		}
		c.clusters[clusterdef] = cluster
		c.graph.Clusters = append(c.graph.Clusters, cluster)
	}

	for clusterdef, cluster := range c.clusters {
		cluster.Parent = c.clusters[clusterdef.Parent]
	}
	hier.AddClusterBorders(c.graph)
}

// spaceRoutes favors keeping a bundle together. A line through the
// bundle can cross several routes. Leave a track for each neighboring
// route to turn, up to one on either side. Each route still carries
// only its own lanes, see widenParallel.
func (c *hierComponent) spaceRoutes() {
	for _, e := range c.graph.Edges() {
		n := min(3, c.routeCount(e.From, e.To))
		if e.Flat || n < 2 {
			continue
		}
		if len(e.Chain) == 0 {
			// Direct routes share a single weight.
			if first, _ := c.graph.EdgeBetween(e.From, e.To, 0); first == e {
				c.graph.SetWeight(e.From, e.To, c.graph.Weight(e.From, e.To)*float32(n))
			}
			continue
		}
		if c.graph.Room == nil {
			c.graph.Room = map[hier.ID][2]float32{}
		}
		cost := c.graph.Weight(e.From, e.Chain[0]) * float32(n)
		gap := float32(Length(n-1) * c.graphdef.EdgePadding)
		prev := e.From
		for _, v := range e.Chain {
			c.graph.Room[v.ID] = [2]float32{gap, gap}
			c.graph.SetWeight(prev, v, cost)
			prev = v
		}
		c.graph.SetWeight(prev, e.To, cost)
	}
}

// order orders the nodes in ranks, finds the middle virtual node of every
// labeled edge, which carries the labels, and merges edges
func (c *hierComponent) order() {
	c.spaceRoutes()
	c.graph.ShiftClusters = c.graphdef.Splines != SplinesOrtho
	hier.OrderRanksN(c.graph, c.opts.OrderIterations, c.opts.OrderGroups)

	// the middle virtual node of every labeled edge carries its labels
	for _, edge := range c.graphdef.Edges {
		if edge.Label == "" || edge.loop() {
			continue
		}
		if e, _ := c.hierEdge(edge); e != nil && len(e.Chain) > 0 {
			mid := e.Chain[len(e.Chain)/2]
			c.labelNode[mid] = append(c.labelNode[mid], edge)
		}
	}

	if c.graphdef.MergeEdges && c.graphdef.Splines == SplinesOrtho {
		// the edges of nets run as trees instead, see netStars
		others := slices.DeleteFunc(slices.Clone(c.graphdef.Edges), func(edge *ledge) bool { return edge.Net != "" })
		mergeEdges(c.graphdef.merged, others, func(node *lnode) int { return c.hnode(node).Rank })
	}
	if c.graphdef.Splines == SplinesOrtho {
		c.netStars()
	}
}
