package hier

import (
	"iter"
	"slices"
	"strconv"
)

// Graph is the basic graph
type Graph struct {
	Nodes Nodes
	// SameRank groups nodes that must share a rank
	SameRank []Nodes
	// MinRank and MaxRank hold nodes pinned to the first and last rank
	MinRank, MaxRank Nodes
	// Clusters groups nodes into boxes, see AddClusterBorders
	Clusters []*Cluster
	// Flat holds edges between nodes on the same rank; they are removed
	// from In/Out by Rank and drawn sideways.
	Flat [][2]*Node
	// weights of edges by (src, dst); missing means 1
	weights map[[2]ID]float32
	// edges are the edges by (From, To) as they run, and traced in order,
	// see TraceEdges
	edges  map[[2]ID][]*Edge
	traced []*Edge
	// Unseen holds the edges by (src, dst) that aren't drawn: along a
	// rank, positioning doesn't pull their ends together, see
	// positionSimplex
	Unseen map[[2]ID]bool
	// Backward holds the edges by (src, dst) that Decycle reverses
	// whether or not they close a cycle, such as for the sides their
	// ends are pinned to
	Backward map[[2]ID]bool
	// minlens holds the minimum rank span of edges by (src, dst);
	// missing means 1
	minlens map[[2]ID]int32
	// Ranking
	ByRank []Nodes
	// FamilyGap keeps neighbors in a rank further apart that are children
	// of different fans, so that the children of a node stay together
	FamilyGap float32
	// FlatGap keeps neighbors in a rank further apart that have an edge
	// along the rank between them, see Flat, for the room it takes
	FlatGap   float32
	flatPairs map[[2]ID]bool // the neighbors of FlatGap, see Apart
	// Room is how much further a node keeps from its neighbors in its
	// rank, before and after it, such as for the edges that leave it
	// sideways
	Room map[ID][2]float32
	// EndGap is how far apart packed ends of edges on a side of a node
	// are, from its anchor on, within its EndRoom; 0 when they aren't
	// packed, see Position
	EndGap float32
	// Ports holds where edges end along their nodes, by the source and
	// target of the edge as it runs down the ranks: the offsets at each,
	// as a part of the node's width from its middle, within ±0.5; missing
	// is the middle. The median ordering puts the neighbors of a node in
	// the order of their ends on it, see OrderRanksByMedian.
	Ports map[[2]ID][2]float32
	// ShiftClusters makes ordering move whole clusters at the end, see
	// OrderRanksClusters. It suits edges drawn diagonally, which cut
	// across a cluster box in the way; orthogonal ones drew worse with it.
	ShiftClusters bool
	// AlignPorts makes positioning line up the ends Ports puts on the
	// nodes, rather than the nodes, so that an edge between fields runs
	// straight. It suits orthogonal edges, which otherwise jog where the
	// fields don't line up; diagonal edges and text drew worse with it.
	AlignPorts bool
	// Ortho tells positioning that edges are routed orthogonally: virtual
	// nodes of long edges stay where positioning aligns them, in line
	// with an end, to save bends, rather than moving so that the edges
	// run diagonally, see Position.
	Ortho bool
	// CenterFans makes balanced positioning put a node over the middle of
	// its children, for edges that merge into a fork, see centerFans.
	CenterFans bool

	// scratch buffers of bilayerCrossings
	crossEdges []crossEdge
	crossEnds  []crossEnd
	crossTos   []float32
	crossTree  []float32
}

// Apart returns how much further apart than their halves neighbors a and
// b in a rank keep, a before b: FamilyGap between the children of
// different fans, FlatGap between nodes with an edge along the rank
// between them, and the Room of each
func (graph *Graph) Apart(a, b *Node) float32 {
	gap := float32(0)
	fan := func(node *Node) bool { return !node.Virtual && len(node.In) == 1 && len(node.In[0].Out) > 1 }
	if fan(a) && fan(b) && a.In[0] != b.In[0] {
		gap += graph.FamilyGap
	}
	if graph.FlatGap > 0 {
		if graph.flatPairs == nil {
			graph.flatPairs = map[[2]ID]bool{}
			for _, flat := range graph.Flat {
				graph.flatPairs[[2]ID{flat[0].ID, flat[1].ID}] = true
				graph.flatPairs[[2]ID{flat[1].ID, flat[0].ID}] = true
			}
		}
		if graph.flatPairs[[2]ID{a.ID, b.ID}] {
			gap += graph.FlatGap
		}
	}
	return gap + graph.Room[a.ID][1] + graph.Room[b.ID][0]
}

// ID is an unique identifier to a Node
type ID uint32

// Node is the basic information about a node
type Node struct {
	ID ID

	// the flags sit beside ID, in what would be padding
	Virtual bool
	// BorderLeft/BorderRight mark the virtual border nodes of a cluster
	BorderLeft, BorderRight bool
	// Carrier marks a virtual node that carries the labels of its edge
	// beside it, see Anchor
	Carrier bool

	// Cluster the node belongs to, if any
	Cluster *Cluster

	In  Nodes
	Out Nodes

	Label string

	// Rank info
	Rank int

	// Ordering info
	Coef  float32
	GridX float32
	Pos   int // index within its rank, see assignPos
	// neighbor positions cached by cachePos, for counting the crossings
	// of neighbors swapped or moved within their rank
	inPos, outPos []int32

	// Visuals
	Center Vector
	Radius Vector
	// Anchor is the x offset from Center where the edge passes through
	// a virtual node, for nodes that carry a label beside the edge
	Anchor float32
	// EndRoom is how far packed ends of edges on a side can spread from
	// the anchor, see Graph.EndGap
	EndRoom float32
}

// String returns node label
func (node *Node) String() string {
	if node.Label == "" && node.Virtual {
		return "v" + strconv.Itoa(int(node.ID))
	}
	if node.Label == "" {
		return "#" + strconv.Itoa(int(node.ID))
	}
	return node.Label
}

// InDegree returns count of inbound edges
func (node *Node) InDegree() int { return len(node.In) }

// OutDegree returns count of outbound edges
func (node *Node) OutDegree() int { return len(node.Out) }

// Chain yields node and the virtual nodes after it, down the chain of
// virtual nodes it starts, up to the first node that is not virtual
func (node *Node) Chain() iter.Seq[*Node] {
	return func(yield func(*Node) bool) {
		for n := node; n.Virtual && len(n.Out) > 0; n = n.Out[0] {
			if !yield(n) {
				return
			}
		}
	}
}

// ChainEnd follows node down the chain of virtual nodes it starts, to the
// first node that is not virtual, or the virtual node the chain stops at
func (node *Node) ChainEnd() *Node {
	for node.Virtual && len(node.Out) > 0 {
		node = node.Out[0]
	}
	return node
}

// Adjacent returns the nodes above node, In, when above is set, otherwise
// the nodes below it, Out
func (node *Node) Adjacent(above bool) Nodes {
	if above {
		return node.In
	}
	return node.Out
}

// IsBorder reports whether node is a left or right border of a cluster
func (node *Node) IsBorder() bool { return node.BorderLeft || node.BorderRight }

// IsChainLink reports whether node is a virtual node with one edge in and
// one edge out
func (node *Node) IsChainLink() bool {
	return node.Virtual && len(node.In) == 1 && len(node.Out) == 1
}

// medians returns the indexes of the lower and upper median of n sorted
// values; they are the same when n is odd
func medians(n int) (lo, hi int) { return (n - 1) / 2, n / 2 }

// Vector represents a 2D vector
type Vector struct {
	X, Y float32
}

// NewGraph creates an empty graph
func NewGraph() *Graph { return &Graph{} }

// ensureNode adds nodes until we have reached id
func (graph *Graph) ensureNode(id int) {
	for id >= len(graph.Nodes) {
		graph.AddNode()
	}
}

// NodeCount returns count of nodes
func (graph *Graph) NodeCount() int { return len(graph.Nodes) }

// AddNode adds a new node and returns it's ID
func (graph *Graph) AddNode() *Node {
	node := &Node{ID: ID(len(graph.Nodes))}
	graph.Nodes = append(graph.Nodes, node)
	return node
}

// AddEdge adds a new edge with weight 1
func (graph *Graph) AddEdge(src, dst *Node) {
	src.Out.Append(dst)
	dst.In.Append(src)
}

// AddWeightedEdge adds a new edge with the given weight.
// Heavier edges are kept shorter and straighter.
func (graph *Graph) AddWeightedEdge(src, dst *Node, weight float32) {
	graph.AddEdge(src, dst)
	graph.SetWeight(src, dst, weight)
}

// Weight returns the weight of edge src -> dst
func (graph *Graph) Weight(src, dst *Node) float32 {
	if len(graph.weights) == 0 {
		return 1
	}
	if w, ok := graph.weights[[2]ID{src.ID, dst.ID}]; ok {
		return w
	}
	return 1
}

// edgeWeight returns the weight of the edge between a and b, either way
func (graph *Graph) edgeWeight(a, b *Node) float32 {
	if a.Rank < b.Rank {
		return graph.Weight(a, b)
	}
	return graph.Weight(b, a)
}

// SetWeight sets the weight of edge src -> dst
func (graph *Graph) SetWeight(src, dst *Node, weight float32) {
	if weight == 1 {
		delete(graph.weights, [2]ID{src.ID, dst.ID})
		return
	}
	if graph.weights == nil {
		graph.weights = map[[2]ID]float32{}
	}
	graph.weights[[2]ID{src.ID, dst.ID}] = weight
}

// srcPort returns where on src the edge src -> dst ends, see Ports
func (graph *Graph) srcPort(src, dst *Node) float32 { return graph.Ports[[2]ID{src.ID, dst.ID}][0] }

// dstPort returns where on dst the edge src -> dst ends, see Ports
func (graph *Graph) dstPort(src, dst *Node) float32 { return graph.Ports[[2]ID{src.ID, dst.ID}][1] }

// ports returns where on src and on dst the edge src -> dst ends, see
// Ports
func (graph *Graph) ports(src, dst *Node) (from, to float32) {
	p := graph.Ports[[2]ID{src.ID, dst.ID}]
	return p[0], p[1]
}

// MinLen returns the minimum number of ranks edge src -> dst must span
func (graph *Graph) MinLen(src, dst *Node) int32 {
	if len(graph.minlens) == 0 {
		return 1
	}
	if n, ok := graph.minlens[[2]ID{src.ID, dst.ID}]; ok {
		return n
	}
	return 1
}

// SetMinLen sets the minimum number of ranks edge src -> dst must span
func (graph *Graph) SetMinLen(src, dst *Node, minlen int32) {
	if minlen < 0 {
		minlen = 0
	}
	if minlen == 1 {
		delete(graph.minlens, [2]ID{src.ID, dst.ID})
		return
	}
	if graph.minlens == nil {
		graph.minlens = map[[2]ID]int32{}
	}
	graph.minlens[[2]ID{src.ID, dst.ID}] = minlen
}

// forgetEdge drops the weight and minimum length of edge src -> dst
func (graph *Graph) forgetEdge(src, dst *Node) {
	delete(graph.weights, [2]ID{src.ID, dst.ID})
	delete(graph.minlens, [2]ID{src.ID, dst.ID})
}

// reverseEdge turns every copy of src -> dst into dst -> src, with its
// weight and minimum length, which add to those of an edge already the
// other way
func (graph *Graph) reverseEdge(src, dst *Node) {
	weight, minlen := graph.Weight(src, dst), graph.MinLen(src, dst)
	merge := slices.Contains(dst.Out, src)
	if merge {
		weight += graph.Weight(dst, src)
		minlen = max(minlen, graph.MinLen(dst, src))
	}
	before := len(src.Out)
	src.Out.Remove(dst)
	dst.In.Remove(src)
	graph.forgetEdge(src, dst)
	if !merge {
		for range before - len(src.Out) {
			graph.AddEdge(dst, src)
		}
	}
	graph.SetWeight(dst, src, weight)
	graph.SetMinLen(dst, src, minlen)
}

// InWeight returns the total weight of incoming edges
func (graph *Graph) InWeight(node *Node) float32 {
	total := float32(0)
	for _, src := range node.In {
		total += graph.Weight(src, node)
	}
	return total
}

// OutWeight returns the total weight of outgoing edges
func (graph *Graph) OutWeight(node *Node) float32 {
	total := float32(0)
	for _, dst := range node.Out {
		total += graph.Weight(node, dst)
	}
	return total
}

// Roots returns nodes without any incoming edges
func (graph *Graph) Roots() Nodes {
	nodes := Nodes{}
	for _, node := range graph.Nodes {
		if node.InDegree() == 0 {
			nodes.Append(node)
		}
	}
	return nodes
}

// CountRoots returns count of roots
func (graph *Graph) CountRoots() int {
	total := 0
	for _, node := range graph.Nodes {
		if node.InDegree() == 0 {
			total++
		}
	}
	return total
}

// CountEdges counts all edges, including duplicates
func (graph *Graph) CountEdges() int {
	total := 0
	for _, src := range graph.Nodes {
		total += len(src.Out)
	}
	return total
}

// CountUndirectedLinks counts unique edges in the graph excluding loops
func (graph *Graph) CountUndirectedLinks() int {
	counted := map[[2]ID]struct{}{}

	for _, src := range graph.Nodes {
		for _, dst := range src.Out {
			if src == dst {
				continue
			}

			a, b := src.ID, dst.ID
			if a > b {
				a, b = b, a
			}

			counted[[2]ID{a, b}] = struct{}{}
		}
	}

	return len(counted)
}

func abs(x float32) float32 { return max(x, -x) }
