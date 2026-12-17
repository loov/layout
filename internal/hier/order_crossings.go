package hier

import (
	"cmp"
	"slices"
)

// Crossing counts require up-to-date Node.Pos, see assignPos.
// Each crossing counts the product of the two edge weights.

// crossingsBothWays returns the crossings of u and v with u left of v, and
// with v left of u, visiting each neighbor pair once. Without weights and
// ports it counts from the neighbor positions cached by cachePos.
func (graph *Graph) crossingsBothWays(u, v *Node) (uv, vu float32) {
	if len(graph.weights) == 0 && len(graph.Ports) == 0 {
		return crossingsByPos(u, v)
	}

	// where the edges end on the neighbors, see Ports
	in := func(w, u *Node) float32 { return float32(w.Pos) + graph.srcPort(w, u) }
	out := func(u, w *Node) float32 { return float32(w.Pos) + graph.dstPort(u, w) }
	for _, w := range u.In {
		for _, z := range v.In {
			if zx, wx := in(z, v), in(w, u); zx < wx {
				uv += graph.Weight(w, u) * graph.Weight(z, v)
			} else if zx > wx {
				vu += graph.Weight(w, u) * graph.Weight(z, v)
			}
		}
	}

	for _, w := range u.Out {
		for _, z := range v.Out {
			if zx, wx := out(v, z), out(u, w); zx < wx {
				uv += graph.Weight(u, w) * graph.Weight(v, z)
			} else if zx > wx {
				vu += graph.Weight(u, w) * graph.Weight(v, z)
			}
		}
	}

	return uv, vu
}

// crossingsByPos counts unweighted crossings of u left of v and v left of u
// from the cached neighbor position arrays
func crossingsByPos(u, v *Node) (uv, vu float32) {
	a, b := sidesCrossing(u.inPos, v.inPos)
	c, d := sidesCrossing(u.outPos, v.outPos)
	return float32(a + c), float32(b + d)
}

// sidesCrossing counts the pairs of the sorted positions ws and zs with z
// before w, and with z after w: the crossings of edges to them from nodes
// u and v, with u left of v and with v left of u. When they don't
// overlap, every pair counts the one way.
func sidesCrossing(ws, zs []int32) (before, after int64) {
	switch {
	case len(ws) == 0 || len(zs) == 0:
		return 0, 0
	case zs[len(zs)-1] < ws[0]:
		return int64(len(ws)) * int64(len(zs)), 0
	case zs[0] > ws[len(ws)-1]:
		return 0, int64(len(ws)) * int64(len(zs))
	}
	// On larger sides, advance the two bounds of the equal positions
	// together. Tiny lists are faster to compare directly.
	if len(ws) > 4 && len(zs) > 4 {
		lo, hi := 0, 0
		for _, w := range ws {
			for lo < len(zs) && zs[lo] < w {
				lo++
			}
			hi = max(hi, lo)
			for hi < len(zs) && zs[hi] == w {
				hi++
			}
			before += int64(lo)
			after += int64(len(zs) - hi)
		}
		return before, after
	}
	for _, w := range ws {
		for _, z := range zs {
			if z < w {
				before++
			} else if z > w {
				after++
			}
		}
	}
	return before, after
}

// cachePos caches the positions of the neighbors of the nodes, sorted,
// for crossingsByPos, so that its pair loops stream; they hold while the
// neighbor ranks keep their order
func (nodes Nodes) cachePos() {
	for _, node := range nodes {
		node.inPos = node.inPos[:0]
		for _, src := range node.In {
			node.inPos = append(node.inPos, int32(src.Pos))
		}
		node.outPos = node.outPos[:0]
		for _, dst := range node.Out {
			node.outPos = append(node.outPos, int32(dst.Pos))
		}
		slices.Sort(node.inPos)
		slices.Sort(node.outPos)
	}
}

// assignPos records each node's index within its rank
func (graph *Graph) assignPos() {
	for _, layer := range graph.ByRank {
		layer.assignPos()
	}
}

// assignPos records each node's index within the layer
func (nodes Nodes) assignPos() {
	for i, node := range nodes {
		node.Pos = i
	}
}

// TotalCrossings counts weighted edge crossings between all adjacent ranks,
// and the nodes flat edges pass over
func (graph *Graph) TotalCrossings() float32 {
	graph.assignPos()
	return graph.rangeCrossings(0, len(graph.ByRank)-1)
}

// layerCrossings counts the crossings between the ranks lo to hi
func (graph *Graph) layerCrossings(lo, hi int) float32 {
	total := float32(0)
	for r := lo + 1; r <= hi; r++ {
		total += graph.bilayerCrossings(graph.ByRank[r-1], graph.ByRank[r])
	}
	return total
}

// ranksAround returns the ranks of column, a run of nodes one per rank top
// down, and the ranks next to it
func (graph *Graph) ranksAround(column Nodes) (lo, hi int) {
	return max(column[0].Rank-1, 0), min(column[len(column)-1].Rank+1, len(graph.ByRank)-1)
}

// flatPassOver returns how many nodes the flat edge passes over; it
// crosses each of them, unweighted, so with heavy edges elsewhere it
// hardly counts
func flatPassOver(edge [2]*Node) float32 {
	return float32(max(edge[0].Pos, edge[1].Pos) - min(edge[0].Pos, edge[1].Pos) - 1)
}

// crossEdge is the leaf of the tree of bilayerCrossings an edge reaches,
// and its weight
type crossEdge struct {
	at     int
	weight float32
}

// crossEnd is where an edge leaves and reaches its ranks, with ports
type crossEnd struct{ from, to, weight float32 }

// bilayerCrossings counts weighted crossings between two adjacent layers in
// O(E log V) with an accumulator tree over where the edges reach the
// lower layer: in the order they leave upper, the crossings are the pairs
// that reach lower the other way round. Edges end where Ports puts them
// on their nodes.
func (graph *Graph) bilayerCrossings(upper, lower Nodes) float32 {
	if len(lower) == 0 {
		return 0
	}

	edges := graph.crossEdges[:0]
	leaves := len(lower)
	if len(graph.Ports) == 0 {
		// the leaves are the positions in lower
		for _, u := range upper {
			start := len(edges)
			for _, v := range u.Out {
				edges = append(edges, crossEdge{v.Pos, graph.Weight(u, v)})
			}
			slices.SortFunc(edges[start:], func(a, b crossEdge) int { return a.at - b.at })
		}
	} else {
		// ends of different nodes can meet, so sort them all, and the
		// leaves are the places edges reach, in order
		ends := graph.crossEnds[:0]
		for _, u := range upper {
			for _, v := range u.Out {
				from, to := graph.ports(u, v)
				ends = append(ends, crossEnd{float32(u.Pos) + from, float32(v.Pos) + to, graph.Weight(u, v)})
			}
		}

		slices.SortFunc(ends, func(a, b crossEnd) int {
			if a.from != b.from {
				return cmp.Compare(a.from, b.from)
			}
			return cmp.Compare(a.to, b.to)
		})
		tos := resize(graph.crossTos, len(ends))
		for i, e := range ends {
			tos[i] = e.to
		}
		slices.Sort(tos)
		tos = slices.Compact(tos)
		for _, e := range ends {
			at, _ := slices.BinarySearch(tos, e.to)
			edges = append(edges, crossEdge{at, e.weight})
		}
		leaves = len(tos)
		graph.crossEnds, graph.crossTos = ends, tos
	}

	// inner nodes of the tree hold summed weights
	first := 1
	for first < leaves {
		first *= 2
	}
	graph.crossEdges = edges
	tree := resize(graph.crossTree, 2*first)
	clear(tree)
	graph.crossTree = tree
	total := float32(0)
	for _, e := range edges {
		i := first + e.at
		tree[i] += e.weight
		for i > 1 {
			if i%2 == 0 {
				total += e.weight * tree[i+1] // edges already seen to the right
			}
			i /= 2
			tree[i] += e.weight
		}
	}

	return total
}

// TotalEdgeLength sums the weighted horizontal distance, in positions,
// between the ends of every edge; a secondary ordering objective.
func (graph *Graph) TotalEdgeLength() float32 {
	graph.assignPos()
	total := float32(0)
	for _, src := range graph.Nodes {
		for _, dst := range src.Out {
			total += graph.Weight(src, dst) * abs(float32(src.Pos-dst.Pos))
		}
	}

	return total
}

// edgeLength sums the horizontal distance of node's edges given it sits at pos
func (graph *Graph) edgeLength(node *Node, pos int) float32 {
	total := float32(0)
	for _, src := range node.In {
		total += graph.Weight(src, node) * abs(float32(src.Pos-pos))
	}

	for _, dst := range node.Out {
		total += graph.Weight(node, dst) * abs(float32(dst.Pos-pos))
	}

	return total
}
