package hier

import (
	"cmp"
	"math"
	"slices"
)

// Cluster is a group of nodes drawn inside a common box.
type Cluster struct {
	Members Nodes
	// Parent is the enclosing cluster, if any
	Parent *Cluster
	// Left and Right are virtual border nodes, one per rank the cluster
	// spans starting at MinRank; ordering keeps all members between them
	// and positioning aligns them vertically.
	Left, Right      Nodes
	MinRank, MaxRank int
	// MinWidth is the least width of the box around the borders, such as
	// for a label
	MinWidth float32
}

// AddClusterBorders creates border nodes for every cluster and assigns
// cluster membership to virtual nodes of edges inside a cluster. Must run
// after AddVirtuals and before ordering.
func AddClusterBorders(graph *Graph) {
	if len(graph.Clusters) == 0 {
		return
	}

	// nodes belong to their innermost cluster
	for _, cluster := range graph.Clusters {
		for _, node := range cluster.Members {
			if node.Cluster == nil || node.Cluster.depth() < cluster.depth() {
				node.Cluster = cluster
			}
		}
	}

	// rank spans from the real members
	rankSpan := func(cluster *Cluster) {
		cluster.MinRank, cluster.MaxRank = math.MaxInt, -1
		for _, node := range cluster.Members {
			cluster.MinRank = min(cluster.MinRank, node.Rank)
			cluster.MaxRank = max(cluster.MaxRank, node.Rank)
		}
	}

	for _, cluster := range graph.Clusters {
		rankSpan(cluster)
	}

	// a virtual node belongs to the innermost cluster of either end whose
	// ranks it is on: a chain is inside the cluster it leaves until the
	// cluster's last rank, and inside the one it enters from its first
	for _, src := range graph.Nodes {
		if src.Virtual {
			continue
		}
		for _, out := range src.Out {
			dst := out.ChainEnd()
			for v := range out.Chain() {
				var owner *Cluster
				for c := src.Cluster; c != nil; c = c.Parent {
					if v.Rank <= c.MaxRank && (owner == nil || c.depth() > owner.depth()) {
						owner = c
					}
				}
				for c := dst.Cluster; c != nil; c = c.Parent {
					if v.Rank >= c.MinRank && (owner == nil || c.depth() > owner.depth()) {
						owner = c
					}
				}
				if owner != nil {
					v.Cluster = owner
					owner.Members.Append(v)
				}
			}
		}
	}

	for _, cluster := range graph.Clusters {
		var prevLeft, prevRight *Node
		for rank := cluster.MinRank; rank <= cluster.MaxRank; rank++ {
			left, right := graph.AddNode(), graph.AddNode()
			for _, border := range []*Node{left, right} {
				border.Rank = rank
				border.Virtual = true
				border.Cluster = cluster
				graph.ByRank[rank].Append(border)
			}
			left.BorderLeft, right.BorderRight = true, true
			cluster.Left.Append(left)
			cluster.Right.Append(right)
			// chain borders so positioning keeps them vertical
			if prevLeft != nil {
				graph.AddWeightedEdge(prevLeft, left, borderWeight)
				graph.AddWeightedEdge(prevRight, right, borderWeight)
			}
			prevLeft, prevRight = left, right
		}
	}
}

func (cluster *Cluster) depth() int {
	d := 0
	for c := cluster; c != nil; c = c.Parent {
		d++
	}
	return d
}

// borderWeight makes border chains expensive to cross and keeps them straight
const borderWeight = 8

// clusterCoef gives all nodes of a cluster in the layer the mean of their
// Coef values so that the median sweep moves the cluster as a block
func clusterCoef(layer Nodes) {
	sum := map[*Cluster]float32{}
	count := map[*Cluster]int{}
	for _, node := range layer {
		if node.Cluster != nil {
			sum[node.Cluster] += node.Coef
			count[node.Cluster]++
		}
	}

	for _, node := range layer {
		if node.Cluster != nil {
			node.Coef = sum[node.Cluster] / float32(count[node.Cluster])
		}
	}
}

// borderSide orders a cluster's left border first and right border last
func borderSide(node *Node) int {
	switch {
	case node.BorderLeft:
		return -1
	case node.BorderRight:
		return 1
	}

	return 0
}

// orderClusters makes every cluster contiguous in every rank, with its left
// border first and right border last, keeping the relative order otherwise.
func orderClusters(graph *Graph) {
	if len(graph.Clusters) == 0 {
		return
	}
	graph.assignPos()
	clusterIndex := make(map[*Cluster]int, len(graph.Clusters))
	for i, c := range graph.Clusters {
		clusterIndex[c] = i
	}

	// bary is the mean position of a node's neighbors in the ranks above
	// and below, which decides on which side of a cluster a node at the
	// cluster's mean position goes
	bary := func(node *Node) float64 {
		sum := 0.0
		n := 0
		for _, adj := range [2]Nodes{node.In, node.Out} {
			for _, other := range adj {
				sum += float64(other.Pos)
				n++
			}
		}

		if n == 0 {
			return float64(node.Pos)
		}
		return sum / float64(n)
	}

	for _, layer := range graph.ByRank {
		// cluster key: mean position and neighbor position of its nodes in
		// this layer, for the cluster and each enclosing cluster; borders
		// only count for the position
		sum := map[*Cluster]float64{}
		near := map[*Cluster]float64{}
		count := map[*Cluster]int{}
		nearCount := map[*Cluster]int{}
		for _, node := range layer {
			for c := node.Cluster; c != nil; c = c.Parent {
				sum[c] += float64(node.Pos)
				count[c]++
				if !node.IsBorder() {
					near[c] += bary(node)
					nearCount[c]++
				}
			}
		}

		// node key: means from the outermost cluster inward, each followed
		// by the cluster's index so that siblings with equal means don't
		// mix, then the node's own position; borders sort to the ends of
		// their cluster
		keys := make([][]float64, len(layer))
		for i, node := range layer {
			var key []float64
			for c := node.Cluster; c != nil; c = c.Parent {
				key = append(key, float64(clusterIndex[c]), near[c]/float64(max(nearCount[c], 1)), sum[c]/float64(count[c]))
			}
			slices.Reverse(key)
			last := float64(node.Pos)
			if side := borderSide(node); side != 0 {
				last = math.Inf(side)
			}
			keys[i] = append(key, last, bary(node))
		}

		index := make(map[*Node]int, len(layer))
		for i, node := range layer {
			index[node] = i
		}

		// a node outside a cluster whose position ties with the cluster's
		// mean goes to the side of its neighbors, and with those tied too
		// before all of the cluster, never among its nodes; equal keys
		// keep the current order
		slices.SortStableFunc(layer, func(x, y *Node) int {
			a, b := index[x], index[y]
			if c := slices.Compare(keys[a], keys[b]); c != 0 {
				return c
			}
			if c := cmp.Compare(borderSide(x), borderSide(y)); c != 0 {
				return c
			}
			return cmp.Compare(a, b)
		})
		layer.assignPos()
	}
}

// AlignClusterBorders moves every cluster's left borders to the leftmost
// of them and its right borders to the rightmost, widened on both sides to
// MinWidth, so that each side shares one x coordinate. Nodes in the way are
// pushed aside: one pass pushes right and one pushes left, and nodes end
// up at the mean of both, which keeps the borders aligned and the nodes
// apart as both passes do. Must run after positioning.
func AlignClusterBorders(graph *Graph) {
	if len(graph.Clusters) == 0 {
		return
	}
	type gap struct {
		to  ID
		min float32
	}
	n := graph.NodeCount()

	// class merges the borders on one side of a cluster into one position,
	// which wants to be at target and stays gap.min left of gap.to
	class := make([]ID, n)
	target := make([]float32, n)

	// clusters whose order contradicts another's across ranks can't line
	// up, they stay as they are
	stuck := map[*Cluster]bool{}
	for {
		for _, node := range graph.Nodes {
			class[node.ID] = node.ID
			target[node.ID] = node.Center.X
		}
		gaps := make([][]gap, n)
		for _, cluster := range graph.Clusters {
			if stuck[cluster] || len(cluster.Left) == 0 {
				continue
			}
			left, right := cluster.Left[0], cluster.Right[0]
			minLeft, maxRight := float32(math.Inf(1)), float32(math.Inf(-1))
			for i := range cluster.Left {
				class[cluster.Left[i].ID], class[cluster.Right[i].ID] = left.ID, right.ID
				minLeft = min(minLeft, cluster.Left[i].Center.X)
				maxRight = max(maxRight, cluster.Right[i].Center.X)
			}

			// widen to the least width by moving both borders out, so that
			// the members stay centered
			grow := max(0, cluster.MinWidth-(maxRight+right.Radius.X-minLeft+left.Radius.X))
			target[left.ID], target[right.ID] = minLeft-grow/2, maxRight+grow/2
			if cluster.MinWidth > 0 {
				gaps[left.ID] = append(gaps[left.ID], gap{right.ID, cluster.MinWidth - left.Radius.X - right.Radius.X})
			}
		}

		for _, layer := range graph.ByRank {
			for i := 1; i < len(layer); i++ {
				a, b := layer[i-1], layer[i]
				gaps[class[a.ID]] = append(gaps[class[a.ID]], gap{class[b.ID], a.Radius.X + b.Radius.X + graph.Apart(a, b)})
			}
		}

		// topological order of the classes
		indeg := make([]int, n)
		for _, out := range gaps {
			for _, g := range out {
				indeg[g.to]++
			}
		}
		var order []ID
		for _, node := range graph.Nodes {
			if class[node.ID] == node.ID && indeg[node.ID] == 0 {
				order = append(order, node.ID)
			}
		}
		for i := 0; i < len(order); i++ {
			for _, g := range gaps[order[i]] {
				if indeg[g.to]--; indeg[g.to] == 0 {
					order = append(order, g.to)
				}
			}
		}

		cyclic := false
		for _, cluster := range graph.Clusters {
			if !stuck[cluster] && len(cluster.Left) > 0 && (indeg[cluster.Left[0].ID] > 0 || indeg[cluster.Right[0].ID] > 0) {
				stuck[cluster] = true
				cyclic = true
			}
		}
		if cyclic {
			continue
		}

		right, left := slices.Clone(target), slices.Clone(target)
		for _, v := range order {
			for _, g := range gaps[v] {
				right[g.to] = max(right[g.to], right[v]+g.min)
			}
		}
		for _, v := range slices.Backward(order) {
			for _, g := range gaps[v] {
				left[v] = min(left[v], left[g.to]-g.min)
			}
		}
		for _, node := range graph.Nodes {
			c := class[node.ID]
			node.Center.X = (left[c] + right[c]) / 2
		}
		break
	}

	flushLeft(graph)
}

// OrderRanksClusters moves every cluster as a whole, in all of its ranks
// at once, past the nodes and sibling clusters beside it, and keeps the
// shift that crosses least. Sweeps move a rank at a time, and the borders
// of a cluster spanning many ranks cross heavily wherever one rank of it
// moves alone, so without this a tall cluster stays on the side it
// started on even when the edges around it want it on the other.
func OrderRanksClusters(graph *Graph) (moves int) {
	for _, cluster := range graph.Clusters {
		if cluster.shift(graph) {
			moves++
		}
	}
	return moves
}

// shift moves cluster by the number of items, nodes or sibling clusters,
// in each of its ranks that crosses least, see OrderRanksClusters, and
// reports whether it moved
func (cluster *Cluster) shift(graph *Graph) bool {
	graph.assignPos()
	lo, hi := max(cluster.MinRank-1, 0), min(cluster.MaxRank+1, len(graph.ByRank)-1)

	// item is the sibling cluster node is in, or node itself
	item := func(node *Node) any {
		for c := node.Cluster; c != nil; c = c.Parent {
			if c.Parent == cluster.Parent {
				return c
			}
		}
		return node
	}

	// per rank: the items before and after the cluster within its parent,
	// each a run of nodes, and the parts of the rank outside the parent
	type rank struct {
		head, tail Nodes   // outside the parent, or its borders
		before     []Nodes // items left of the cluster
		members    Nodes
		after      []Nodes
	}
	ranks := make([]rank, 0, cluster.MaxRank-cluster.MinRank+1)
	maxBefore, maxAfter := 0, 0
	for i := range cluster.MaxRank - cluster.MinRank + 1 {
		// a copy, as place rebuilds the rank in place
		layer := slices.Clone(graph.ByRank[cluster.MinRank+i])
		left, right := cluster.Left[i].Pos, cluster.Right[i].Pos
		from, to := 0, len(layer)
		if p := cluster.Parent; p != nil {
			from, to = p.Left[i+cluster.MinRank-p.MinRank].Pos+1, p.Right[i+cluster.MinRank-p.MinRank].Pos
		}
		runs := func(nodes Nodes) []Nodes {
			var items []Nodes
			for k, node := range nodes {
				if k > 0 && item(node) == item(nodes[k-1]) {
					items[len(items)-1] = append(items[len(items)-1], node)
				} else {
					items = append(items, Nodes{node})
				}
			}
			return items
		}
		r := rank{
			head:    layer[:from],
			tail:    layer[to:],
			before:  runs(layer[from:left]),
			members: layer[left : right+1],
			after:   runs(layer[right+1 : to]),
		}
		maxBefore, maxAfter = max(maxBefore, len(r.before)), max(maxAfter, len(r.after))
		ranks = append(ranks, r)
	}

	// place puts the cluster k items to the right of where it is, or as
	// far as there are items, in every rank
	place := func(k int) {
		for i, r := range ranks {
			items := append(slices.Clone(r.before), r.after...)
			at := min(max(len(r.before)+k, 0), len(items))
			layer := graph.ByRank[cluster.MinRank+i][:0]
			layer = append(layer, r.head...)
			for _, it := range items[:at] {
				layer = append(layer, it...)
			}
			layer = append(layer, r.members...)
			for _, it := range items[at:] {
				layer = append(layer, it...)
			}
			layer = append(layer, r.tail...)
			graph.ByRank[cluster.MinRank+i] = layer
			layer.assignPos()
		}
	}

	best, bestCost := 0, graph.rangeCrossings(lo, hi)
	for k := -maxBefore; k <= maxAfter; k++ {
		if k == 0 {
			continue
		}
		place(k)
		if cost := graph.rangeCrossings(lo, hi); cost < bestCost {
			best, bestCost = k, cost
		}
	}
	place(best)
	return best != 0
}

// orderClusterFlats restores flat precedence where grouping a cluster
// moved a member across its neighbor. Sort sibling blocks at their
// common parent, using each cluster's left border to stand for the block.
func orderClusterFlats(graph *Graph) {
	var ranks map[int]bool
	for _, f := range graph.Flat {
		if f[0].Pos > f[1].Pos {
			if ranks == nil {
				ranks = map[int]bool{}
			}
			ranks[f[0].Rank] = true
		}
	}
	if len(ranks) == 0 {
		return
	}

	var edges [][2]*Node
	for _, f := range graph.Flat {
		if !ranks[f[0].Rank] {
			continue
		}
		a, b := f[0].Cluster, f[1].Cluster
		for a != b {
			if a.depth() >= b.depth() {
				f[0] = a.Left[f[0].Rank-a.MinRank]
				a = a.Parent
			} else {
				f[1] = b.Left[f[1].Rank-b.MinRank]
				b = b.Parent
			}
		}
		edges = append(edges, f)
	}
	flat := newFlatOrder(edges)
	for rank := range ranks {
		layer := graph.ByRank[rank]
		groups := map[*Cluster]Nodes{}
		for _, n := range layer {
			if n.BorderRight {
				continue
			}
			parent := n.Cluster
			if n.BorderLeft {
				parent = parent.Parent
			}
			groups[parent] = append(groups[parent], n)
		}
		out := layer[:0]
		var emit func(*Cluster)
		emit = func(parent *Cluster) {
			nodes := groups[parent]
			flat.fix(nodes)
			for _, n := range nodes {
				out = append(out, n)
				if n.BorderLeft {
					emit(n.Cluster)
					out = append(out, n.Cluster.Right[rank-n.Cluster.MinRank])
				}
			}
		}
		emit(nil)
		layer.assignPos()
	}
}
