package hier

// maxChainPasses bounds the passes of OrderRanksChains; every move saves
// crossings, so the cap only bounds the time on large graphs
const maxChainPasses = 8

// OrderRanksChains shifts the virtual chain of every long edge as a whole
// one position left or right while that reduces crossings.
// Transpose and sift move one node at a time. A chain beside a node
// with an edge crossing it often costs the same on either side of
// the node in any single rank.
func OrderRanksChains(graph *Graph) (moves int) {
	graph.assignPos()
	var chains []Nodes
	for _, src := range graph.Nodes {
		if src.Virtual {
			continue
		}
		for _, next := range src.Out {
			var chain Nodes
			for v := range next.Chain() {
				if v.IsBorder() {
					break
				}
				chain.Append(v)
			}
			if len(chain) > 1 {
				chains = append(chains, chain)
			}
		}
	}

	// Flat ends keep their relative order as only virtual nodes pass
	// them. Moving an end right adds one crossing per edge to its left
	// and removes one per edge to its right.
	var delta []float32
	if len(graph.Flat) > 0 {
		delta = make([]float32, len(graph.Nodes))
		for _, e := range graph.Flat {
			a, b := e[0], e[1]
			if a.Pos > b.Pos {
				a, b = b, a
			}
			delta[a.ID]--
			delta[b.ID]++
		}
	}

	// swap returns the change in flat crossings as the neighbors move
	// the other way.
	swap := func(chain Nodes, dir int) (change float32) {
		for _, v := range chain {
			layer := graph.ByRank[v.Rank]
			u := layer[v.Pos+dir]
			if delta != nil {
				change -= float32(dir) * delta[u.ID]
			}
			layer[v.Pos], layer[u.Pos] = u, v
			v.Pos, u.Pos = u.Pos, v.Pos
		}
		return change
	}

	// movable reports whether every chain node has a neighbor dir away
	// in its cluster to swap with
	movable := func(chain Nodes, dir int) bool {
		for _, v := range chain {
			layer := graph.ByRank[v.Rank]
			k := v.Pos + dir
			if k < 0 || k >= len(layer) {
				return false
			}
			u := layer[k]
			if u.IsBorder() || u.Cluster != v.Cluster {
				return false
			}
		}

		return true
	}

	for range maxChainPasses {
		improved := false
		for _, chain := range chains {
			for _, dir := range [2]int{-1, 1} {
				for movable(chain, dir) {
					lo, hi := graph.ranksAround(chain)
					before := graph.layerCrossings(lo, hi)
					change := swap(chain, dir)
					after := graph.layerCrossings(lo, hi) + change
					if after < before {
						moves++
						improved = true
						continue
					}
					swap(chain, -dir)
					break
				}
			}
		}

		if !improved {
			break
		}
	}

	return moves
}
