package hier

import (
	"math"
	"math/rand"
	"slices"
	"testing"
)

// TestAlignClusterBorders checks on random clustered graphs that every
// cluster's borders line up, that nodes in a rank keep Apart apart (and so
// don't overlap) and that clusters are no wider than their outermost
// borders before aligning, or their least width, plus the room their
// nested clusters take.
func TestAlignClusterBorders(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for i := range 200 {
		graph := GenerateRandomGraph(6+i%15, 0.2, rng)
		perm := rng.Perm(len(graph.Nodes))
		// two sibling clusters, the second one sometimes with a nested one
		var clusters []*Cluster
		for k, members := range [][]int{perm[:3], perm[3:6]} {
			cluster := &Cluster{}
			if k == 0 && rng.Intn(3) == 0 {
				cluster.MinWidth = 300
			}
			for _, id := range members {
				cluster.Members.Append(graph.Nodes[id])
			}
			clusters = append(clusters, cluster)
		}

		if rng.Intn(2) == 0 {
			clusters = append(clusters, &Cluster{Parent: clusters[1], Members: Nodes{graph.Nodes[perm[3]], graph.Nodes[perm[4]]}})
		}

		Decycle(graph)
		Rank(graph)
		AddVirtuals(graph)
		graph.Clusters = clusters
		AddClusterBorders(graph)
		OrderRanks(graph)
		graph.Room = map[ID][2]float32{}
		for _, node := range graph.Nodes {
			node.Radius = Vector{X: 20, Y: 5}
			if node.BorderLeft || node.BorderRight {
				node.Radius.X = 4
			}

			// room beside some nodes, as for edges leaving them sideways
			if !node.Virtual && node.ID%3 == 0 {
				graph.Room[node.ID] = [2]float32{12, 12}
			}
		}

		// Position, recording how wide each cluster is before aligning
		PositionInitial(graph)
		positionSimplex(graph)
		StraightenChains(graph)
		flushLeft(graph)
		need := make([]float32, len(graph.Clusters))
		for c, cluster := range graph.Clusters {
			lo, hi := float32(math.Inf(1)), float32(math.Inf(-1))
			for k := range cluster.Left {
				lo = min(lo, cluster.Left[k].Center.X)
				hi = max(hi, cluster.Right[k].Center.X)
			}
			need[c] = max(hi-lo, cluster.MinWidth-cluster.Left[0].Radius.X-cluster.Right[0].Radius.X)
		}

		// a nested cluster lining up can take room from its parent's
		// other nodes in a rank, which then move aside
		for c, cluster := range graph.Clusters {
			if cluster.Parent != nil {
				need[slices.Index(graph.Clusters, cluster.Parent)] += need[c]
			}
		}
		AlignClusterBorders(graph)

		for _, layer := range graph.ByRank {
			for k := 1; k < len(layer); k++ {
				a, b := layer[k-1], layer[k]
				if a.Center.X+a.Radius.X+graph.Apart(a, b) > b.Center.X-b.Radius.X+1e-3 {
					t.Errorf("graph %d: %v(%.1f) %v(%.1f) closer than their room", i, a, a.Center.X, b, b.Center.X)
				}
			}
		}

		for c, cluster := range graph.Clusters {
			left, right := cluster.Left[0].Center.X, cluster.Right[0].Center.X
			for k := range cluster.Left {
				if l, r := cluster.Left[k].Center.X, cluster.Right[k].Center.X; abs(l-left) > 1e-3 || abs(r-right) > 1e-3 {
					t.Errorf("graph %d cluster %d: rank %d borders %.1f-%.1f, want %.1f-%.1f", i, c, cluster.MinRank+k, l, r, left, right)
				}
			}
			if width := right - left; width > need[c]+1e-3 {
				t.Errorf("graph %d cluster %d: %.1f wide, want at most %.1f", i, c, width, need[c])
			}
			if width := right + cluster.Right[0].Radius.X - left + cluster.Left[0].Radius.X; width < cluster.MinWidth-1e-3 {
				t.Errorf("graph %d cluster %d: box %.1f wide, want at least %.1f", i, c, width, cluster.MinWidth)
			}
		}
	}
}

// TestOrderRanksClusters checks on random clustered graphs that shifting
// whole clusters never adds crossings and keeps every member of a cluster
// between its borders.
func TestOrderRanksClusters(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	moved := 0
	for i := range 200 {
		graph := GenerateRandomGraph(8+i%15, 0.2, rng)
		perm := rng.Perm(len(graph.Nodes))
		outer := &Cluster{}
		for _, id := range perm[:4] {
			outer.Members.Append(graph.Nodes[id])
		}
		inner := &Cluster{Parent: outer, Members: Nodes{graph.Nodes[perm[0]], graph.Nodes[perm[1]]}}
		sibling := &Cluster{}
		for _, id := range perm[4:6] {
			sibling.Members.Append(graph.Nodes[id])
		}

		Decycle(graph)
		Rank(graph)
		AddVirtuals(graph)
		graph.Clusters = []*Cluster{outer, inner, sibling}
		AddClusterBorders(graph)
		OrderRanks(graph)

		before := graph.TotalCrossings()
		moved += OrderRanksClusters(graph)
		if after := graph.TotalCrossings(); after > before {
			t.Fatalf("graph %d: crossings %v -> %v", i, before, after)
		}
		graph.assignPos()
		for _, node := range graph.Nodes {
			for c := node.Cluster; c != nil; c = c.Parent {
				if node.IsBorder() && node.Cluster == c {
					continue
				}
				r := node.Rank - c.MinRank
				if node.Pos <= c.Left[r].Pos || node.Pos >= c.Right[r].Pos {
					t.Fatalf("graph %d: %v at %d outside its cluster %d..%d", i, node, node.Pos, c.Left[r].Pos, c.Right[r].Pos)
				}
			}
		}
	}
	if moved == 0 {
		t.Error("no cluster moved")
	}
}

func TestClusterFlatOrder(t *testing.T) {
	g := NewGraph()
	a, x := g.AddNode(), g.AddNode()
	g.ByRank = []Nodes{{a, x}}
	g.Flat = [][2]*Node{{a, x}}
	c := &Cluster{Members: Nodes{a}}
	g.Clusters = []*Cluster{c}
	AddClusterBorders(g)
	OrderRanks(g)
	if !(c.Left[0].Pos < a.Pos && a.Pos < c.Right[0].Pos && c.Right[0].Pos < x.Pos) {
		t.Fatalf("want cluster before x, got %v", g.ByRank)
	}
}
