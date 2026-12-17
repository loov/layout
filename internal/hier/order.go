package hier

import (
	"cmp"
	"maps"
	"math"
	"slices"
)

// DefaultOrderIterations is the number of ordering sweeps OrderRanks runs
const DefaultOrderIterations = 24

// maxStaleSweeps is how many sweeps in a row may fail to improve on the
// best order before OrderRanksN gives up on a start; later ones rarely do
const maxStaleSweeps = 4

// maxTransposeRounds bounds the sweeps of OrderRanksTranspose; each round
// only revisits changed ranks, and later rounds rarely swap anything
const maxTransposeRounds = 20

// OrderRanks tries to minimize crossing edges
func OrderRanks(graph *Graph) { OrderRanksN(graph, DefaultOrderIterations, false) }

// OrderRanksN tries to minimize crossing edges with the given number of
// median sweeps; more sweeps can find better orders on large graphs. With
// groups, every sweep also moves whole subtrees, see OrderRanksGroups,
// which finds fewer crossings in about twice the time.
func OrderRanksN(graph *Graph, iterations int, groups bool) {
	// like Graphviz, sweep from more than one starting order: a sweep
	// moves nodes one at a time, and can't move a whole column of them
	// out of the way of the edges crossing it
	starts := []func(){
		func() { OrderRanksDepthFirst(graph) },
		func() { orderRanksBreadthFirst(graph, true) },
		func() { orderRanksBreadthFirst(graph, false) },
	}
	var best []Nodes
	var bestCrossings, bestLength float32
	improves := func(first bool) bool {
		crossings := graph.TotalCrossings()
		length := graph.TotalEdgeLength()
		if first || crossings < bestCrossings || (crossings == bestCrossings && length < bestLength) {
			best, bestCrossings, bestLength = saveOrder(graph), crossings, length
			return true
		}
		return false
	}

	for k, start := range starts {
		start()
		enforceOrder(graph)
		improves(k == 0)

		stale := 0
		for i := 0; i < iterations && stale < maxStaleSweeps; i++ {
			OrderRanksByMedian(graph, i%2 == 0)
			OrderRanksSift(graph)
			OrderRanksBlocks(graph)
			if groups {
				OrderRanksGroups(graph)
			}
			OrderRanksTranspose(graph)
			enforceOrder(graph)

			if improves(false) {
				stale = 0
			} else {
				stale++
			}
		}
	}

	// the best order can be one that no transpose has seen, such as a
	// starting one, when every sweep from it ends up worse; blocks move
	// columns, and cluster shifts whole clusters, that the sweeps move a
	// node at a time; shifting clusters in every sweep as well counted
	// fewer crossings but drew more
	graph.ByRank = best
	best = saveOrder(graph)
	OrderRanksBlocks(graph)
	if graph.ShiftClusters {
		OrderRanksClusters(graph)
	}
	OrderRanksTranspose(graph)
	enforceOrder(graph)
	if graph.TotalCrossings() >= bestCrossings {
		graph.ByRank = best
	}
	OrderRanksChains(graph)
	orderTies(graph)
	graph.assignPos()
}

// orderTies puts neighbors in a rank that are as good either way, in
// crossings and edge length, in input order, which is the order of their
// ids; it keeps clusters together and flat edges left to right
func orderTies(graph *Graph) {
	flat := flatNeighbors(graph)

	touching := false
	for _, p := range graph.Ports {
		if abs(p[0]) == 0.5 || abs(p[1]) == 0.5 {
			touching = true
			break
		}
	}
	// every swap puts a pair in order, so this ends
	graph.swapNeighbors(math.MaxInt, func(i int, left, right *Node) bool {
		if right.ID > left.ID || left.Cluster != right.Cluster ||
			left.IsBorder() || right.IsBorder() ||
			slices.Contains(flat[left], right) {
			return false
		}
		if before, after := graph.crossingsBothWays(left, right); before != after {
			return false
		}
		if graph.edgeLength(left, i)+graph.edgeLength(right, i+1) != graph.edgeLength(left, i+1)+graph.edgeLength(right, i) ||
			flatShorter(flat, left, right) != 0 {
			return false
		}
		if !touching {
			return true
		}

		// Ports on adjacent sides can touch. Moving either endpoint
		// can change crossings with the next neighbor as well.
		lo, hi := max(0, left.Rank-1), min(len(graph.ByRank)-1, left.Rank+1)
		before := graph.layerCrossings(lo, hi)
		left.Pos, right.Pos = i+1, i
		after := graph.layerCrossings(lo, hi)
		left.Pos, right.Pos = i, i+1
		return before == after
	})
}

// saveOrder returns a copy of the current rank ordering
func saveOrder(graph *Graph) []Nodes {
	saved := make([]Nodes, len(graph.ByRank))
	for i, layer := range graph.ByRank {
		saved[i] = slices.Clone(layer)
	}
	return saved
}

// setLayer puts the nodes of a rank in the order of nodes, such as one
// saved before a move that didn't help
func (graph *Graph) setLayer(nodes Nodes) {
	layer := graph.ByRank[nodes[0].Rank]
	copy(layer, nodes)
	layer.assignPos()
}

// OrderRanksDepthFirst reorders based on depth first traverse
func OrderRanksDepthFirst(graph *Graph) {
	if len(graph.ByRank) == 0 {
		return
	}

	seen := NewNodeSet(graph.NodeCount())
	ranking := make([]Nodes, len(graph.ByRank))

	var process func(node *Node)
	process = func(src *Node) {
		if !seen.Include(src) {
			return
		}

		ranking[src.Rank].Append(src)
		for _, dst := range src.Out {
			process(dst)
		}
	}

	roots := graph.Roots()
	roots.SortDescending()

	for _, id := range roots {
		process(id)
	}

	graph.ByRank = ranking
}

// OrderRanksByMedian sweeps layers, sorting each by the median position of
// its neighbors in the previously processed layer. down sweeps top-to-bottom
// using incoming edges, otherwise bottom-to-top using outgoing edges.
func OrderRanksByMedian(graph *Graph, down bool) {
	assignGridX(graph)

	// flat edges stay in order as the sweep goes, so that the next rank
	// follows the order they need
	var flat *flatOrder
	if len(graph.Flat) > 0 {
		flat = newFlatOrder(graph.Flat)
	}

	order := make([]int, len(graph.ByRank))
	for i := range order {
		order[i] = i
	}
	if !down {
		slices.Reverse(order)
	}

	for _, r := range order {
		layer := graph.ByRank[r]
		for _, node := range layer {
			node.Coef = medianGridX(graph.portGridX(node, node.Adjacent(down), down), node.GridX)
		}

		clusterCoef(layer)
		slices.SortStableFunc(layer, func(a, b *Node) int {
			if a.Coef != b.Coef {
				return cmp.Compare(a.Coef, b.Coef)
			}
			return cmp.Compare(borderSide(a), borderSide(b))
		})
		if flat != nil {
			layer.assignPos()
			flat.fix(layer)
		}
		for i, node := range layer {
			node.GridX = float32(i)
		}
	}
}

// assignGridX records each node's index within its rank as GridX
func assignGridX(graph *Graph) {
	for _, nodes := range graph.ByRank {
		for i, node := range nodes {
			node.GridX = float32(i)
		}
	}
}

// portGridX returns where the edges of node to the nodes adj, before it
// when down is set and after it otherwise, end on them: their GridX, off
// by where on the node the edge ends, see Graph.Ports
func (graph *Graph) portGridX(node *Node, adj Nodes, down bool) []float32 {
	xs := make([]float32, len(adj))
	for i, n := range adj {
		xs[i] = n.GridX
		if down {
			xs[i] += graph.srcPort(n, node)
		} else {
			xs[i] += graph.dstPort(node, n)
		}
	}

	return xs
}

// medianGridX returns the weighted median of the positions xs, or
// fallback when there are none.
func medianGridX(xs []float32, fallback float32) float32 {
	if len(xs) == 0 {
		return fallback
	}
	slices.Sort(xs)

	m := len(xs) / 2
	switch {
	case len(xs)&1 == 1:
		return xs[m]
	case len(xs) == 2:
		return (xs[0] + xs[1]) / 2
	default:
		left := xs[m-1] - xs[0]
		right := xs[len(xs)-1] - xs[m]
		if left+right == 0 {
			return (xs[m-1] + xs[m]) / 2
		}
		return (xs[m-1]*right + xs[m]*left) / (left + right)
	}
}

// flatNeighbors returns the other ends of the flat edges of every node.
func flatNeighbors(graph *Graph) map[*Node]Nodes {
	flat := map[*Node]Nodes{}
	for _, edge := range graph.Flat {
		flat[edge[0]] = append(flat[edge[0]], edge[1])
		flat[edge[1]] = append(flat[edge[1]], edge[0])
	}
	return flat
}

// flatShorter returns how many fewer nodes the flat edges of neighbors left
// and right pass over when they swap places; a flat edge costs a crossing
// for every node it passes over, see TotalCrossings.
func flatShorter(flat map[*Node]Nodes, left, right *Node) (shorter float32) {
	for _, x := range flat[left] {
		if x.Pos > right.Pos {
			shorter++
		} else if x.Pos < left.Pos {
			shorter--
		}
	}

	for _, x := range flat[right] {
		if x.Pos < left.Pos {
			shorter++
		} else if x.Pos > right.Pos {
			shorter--
		}
	}

	return shorter
}

// enforceOrder restores what the moves of a sweep can break: flat edges
// point right and clusters are contiguous
func enforceOrder(graph *Graph) {
	orderFlatEdges(graph)
	orderClusters(graph)
	if len(graph.Clusters) > 0 {
		orderClusterFlats(graph)
	}
}

// orderFlatEdges ensures the source of every flat edge is left of its
// target, see flatOrder.
func orderFlatEdges(graph *Graph) {
	if len(graph.Flat) == 0 {
		return
	}
	graph.assignPos()
	flat := newFlatOrder(graph.Flat)
	for rank := range graph.ByRank {
		flat.fix(graph.ByRank[rank])
	}
}

// flatOrder holds the flat edges of a graph by node, for putting the
// source of every flat edge left of its target
type flatOrder struct {
	preds map[*Node]int
	succs map[*Node]Nodes
}

func newFlatOrder(edges [][2]*Node) *flatOrder {
	flat := &flatOrder{preds: map[*Node]int{}, succs: map[*Node]Nodes{}}
	for _, edge := range edges {
		flat.preds[edge[1]]++
		flat.succs[edge[0]] = append(flat.succs[edge[0]], edge[1])
	}
	return flat
}

// fix sorts a layer with misordered flat edges topologically, which needs
// Pos up to date in it: the leftmost node whose flat sources are all
// placed goes next, which leaves the other nodes in their order.
func (flat *flatOrder) fix(layer Nodes) {
	misordered := false
	for _, src := range layer {
		for _, dst := range flat.succs[src] {
			misordered = misordered || src.Pos > dst.Pos
		}
	}
	if !misordered {
		return
	}
	preds := maps.Clone(flat.preds)
	placed := make([]bool, len(layer))
	sorted := make(Nodes, 0, len(layer))

	// quadratic in the rank size; a ready queue by position if wide
	// ranks with flat edges get slow
	for len(sorted) < len(layer) {
		// on a cycle of flat edges no node is ready; take the leftmost
		pick := -1
		fallback := -1
		for i, node := range layer {
			if placed[i] {
				continue
			}
			if fallback < 0 {
				fallback = i
			}
			if preds[node] == 0 {
				pick = i
				break
			}
		}

		if pick < 0 {
			pick = fallback
		}
		placed[pick] = true
		sorted = append(sorted, layer[pick])
		for _, dst := range flat.succs[layer[pick]] {
			preds[dst]--
		}
	}

	copy(layer, sorted)
	layer.assignPos()
}

// OrderRanksTranspose swaps adjacent nodes while it reduces crossings, or
// shortens edges without adding crossings.
func OrderRanksTranspose(graph *Graph) (swaps int) {
	flat := flatNeighbors(graph)
	return graph.swapNeighbors(maxTransposeRounds, func(i int, left, right *Node) bool {
		// a swap with a border moves a node into or out of a cluster
		if left.IsBorder() || right.IsBorder() {
			return false
		}
		before, after := graph.crossingsBothWays(left, right)
		after -= flatShorter(flat, left, right)
		if before == after {
			before = graph.edgeLength(left, i) + graph.edgeLength(right, i+1)
			after = graph.edgeLength(left, i+1) + graph.edgeLength(right, i)
		}
		return before > after
	})
}

// swapNeighbors sweeps the ranks, swapping neighbors left and right at i
// and i+1 where swap says so, until a sweep swaps none, at most rounds
// times. swap sees the positions of the neighbors of left and right
// cached, see cachePos.
func (graph *Graph) swapNeighbors(rounds int, swap func(i int, left, right *Node) bool) (swaps int) {
	graph.assignPos()

	// a layer only needs another look when it or a neighbor changed
	dirty := make([]bool, len(graph.ByRank))
	for i := range dirty {
		dirty[i] = true
	}
	for range rounds {
		improved := false
		changed := make([]bool, len(graph.ByRank))
		for r, nodes := range graph.ByRank {
			if !dirty[r] {
				continue
			}

			// neighbor positions don't change while this layer is processed
			nodes.cachePos()
			for i := 0; i+1 < len(nodes); i++ {
				left, right := nodes[i], nodes[i+1]
				if swap(i, left, right) {
					nodes[i], nodes[i+1] = right, left
					left.Pos, right.Pos = i+1, i
					swaps++
					improved = true
					changed[r] = true
				}
			}
		}

		for r := range dirty {
			dirty[r] = changed[r] || (r > 0 && changed[r-1]) || (r+1 < len(changed) && changed[r+1])
		}
		if !improved {
			return swaps
		}
	}

	return swaps
}

// orderRanksBreadthFirst orders the ranks by a breadth first walk in input
// order, from the sources when down, otherwise from the sinks.
func orderRanksBreadthFirst(graph *Graph, down bool) {
	seen := NewNodeSet(graph.NodeCount())
	ranking := make([]Nodes, len(graph.ByRank))
	for _, root := range graph.Nodes {
		if len(root.Adjacent(down)) > 0 || !seen.Include(root) {
			continue
		}
		queue := Nodes{root}
		for len(queue) > 0 {
			node := queue[0]
			queue = queue[1:]
			ranking[node.Rank].Append(node)
			for _, dst := range node.Adjacent(!down) {
				if seen.Include(dst) {
					queue = append(queue, dst)
				}
			}
		}
	}

	graph.ByRank = ranking
}
