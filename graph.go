package layout

// Graph is a set of nodes and edges together with the default styling
// used for nodes that don't specify their own.
type Graph struct {
	ID       string
	Directed bool

	// RankDir is the direction ranks are laid out in, see RankDir constants.
	RankDir RankDir
	// Splines is how edges are routed and drawn, see Splines constants.
	Splines Splines
	// PackEdgeEnds spreads the ends of ortho edges on a side of a node
	// from its start, the left or the top when sideways, an edge padding
	// apart, instead of around the center, and lines nodes up at their
	// first end: the main path of a sideways layout then runs along the
	// top of its nodes. Options.ForText sets it for sideways layouts.
	PackEdgeEnds bool
	// MergeEdges runs the ortho edges that leave a node on the same side
	// from one point, as a single line that branches off towards their
	// targets, and likewise joins the edges that enter a node on the same
	// side before they reach it, so that a node needs room for one end a
	// side. Only edges that look the same merge, and an edge merges at
	// its start or its end, not both, so that the lines can't be read as
	// edges that aren't there. Explicit compass points, fixed ports and labeled
	// edges stay apart. Ends on the same record field can share a run
	// when the router chooses their side. DOT calls this concentrate.
	MergeEdges bool

	// MeasureText returns the width of a single line of text in the
	// given font; the height of a line is LineHeight. When nil, a
	// built-in approximation is used.
	MeasureText func(line string, fontName string, fontSize Length) Length

	// Background fills the whole drawing; nil leaves it transparent.
	// DOT calls this bgcolor.
	Background Color

	// Defaults for nodes and edges that leave the value unset
	LineHeight Length
	FontSize   Length
	Shape      Shape

	// NodePadding is the horizontal space reserved around each node,
	// RowPadding the vertical space between ranks, and EdgePadding the
	// space reserved for an edge passing between nodes.
	NodePadding Length
	RowPadding  Length
	EdgePadding Length

	// NodeByID indexes Nodes by ID. Node and AddNode keep the two in
	// sync; a node appended to Nodes directly is missing from NodeByID,
	// and Node then creates a second node with the same ID. Call Reindex
	// after editing Nodes or node IDs directly.
	NodeByID map[string]*Node
	Nodes    []*Node
	Edges    []*Edge

	// Edge indexes appended edges on demand. A graph built with AddEdge
	// alone never needs the index.
	index *edgeIndex

	// SameRank groups nodes that must be placed on the same rank
	SameRank [][]*Node
	// MinRank and MaxRank pin nodes to the first and last rank of their
	// connected component. A group pinned to both puts the entire
	// component on one rank.
	MinRank, MaxRank []*Node
	// Clusters are groups of nodes drawn inside a box
	Clusters []*Cluster
}

// NewGraph creates an empty undirected graph with default styling.
func NewGraph() *Graph {
	graph := &Graph{}

	graph.LineHeight = 16 * Point
	graph.Shape = Auto

	graph.NodeByID = make(map[string]*Node)
	return graph
}

// NewDigraph creates an empty directed graph with default styling.
func NewDigraph() *Graph {
	graph := NewGraph()
	graph.Directed = true
	return graph
}

// CornerRadius returns the radius that rounded splines, see
// SplinesRounded, round the corners of edge paths by. It is zero for
// straight segments.
func (graph *Graph) CornerRadius() Length {
	if graph.Splines != SplinesRounded {
		return 0
	}
	return 2 * graph.RowPadding
}

// Node finds or creates node with id
func (graph *Graph) Node(id string) *Node {
	if id == "" {
		panic("invalid node id")
	}

	node, found := graph.NodeByID[id]
	if !found {
		node = NewNode(id)
		graph.AddNode(node)
	}
	return node
}

// Edge returns the first edge from one ID to another, creating it if needed.
// Appending edges directly or with AddEdge keeps the lookup order.
// After replacing, reordering or editing endpoints in place, call
// ResetEdgeIndex before using Edge again.
func (graph *Graph) Edge(from, to string) *Edge {
	n := len(graph.Nodes)
	source, target := graph.Node(from), graph.Node(to)
	if n == len(graph.Nodes) {
		if edge := graph.findEdge(source, target); edge != nil {
			return edge
		}
	}
	edge := NewEdge(source, target)
	edge.Directed = graph.Directed
	graph.AddEdge(edge)
	return edge
}

type edgeIndex struct {
	owner *Graph
	count int
	first map[[2]*Node]*Edge
}

func (graph *Graph) findEdge(from, to *Node) *Edge {
	// A shallow copy can append different edges to its slice.
	idx := graph.index
	if idx == nil || idx.owner != graph || idx.count > len(graph.Edges) {
		idx = &edgeIndex{owner: graph, first: make(map[[2]*Node]*Edge, len(graph.Edges))}
		graph.index = idx
	}
	for _, e := range graph.Edges[idx.count:] {
		idx.count++
		if e == nil {
			continue
		}
		pair := [2]*Node{e.From, e.To}
		if idx.first[pair] == nil {
			idx.first[pair] = e
		}
	}
	return idx.first[[2]*Node{from, to}]
}

// ResetEdgeIndex discards the lookup built by Edge. Call it when
// editing existing entries of Edges or changing From or To directly.
func (graph *Graph) ResetEdgeIndex() { graph.index = nil }

// Reindex rebuilds node lookup and clears cached edge lookups after
// bulk edits. The first node with a given nonempty ID wins. Nil entries
// are skipped here and rejected by layout.
func (graph *Graph) Reindex() {
	graph.ResetEdgeIndex()
	graph.NodeByID = make(map[string]*Node, len(graph.Nodes))
	for _, n := range graph.Nodes {
		if n != nil && n.ID != "" && graph.NodeByID[n.ID] == nil {
			graph.NodeByID[n.ID] = n
		}
	}
}

// AddNode adds a new node to Nodes and NodeByID; a node without an ID
// is only added to Nodes.
//
// When a node with the same id already exists it returns false
// and the node is not added.
func (graph *Graph) AddNode(node *Node) bool {
	if node.ID != "" {
		_, found := graph.NodeByID[node.ID]
		if found {
			return false
		}
		if graph.NodeByID == nil {
			graph.NodeByID = make(map[string]*Node)
		}
		graph.NodeByID[node.ID] = node
	}
	graph.Nodes = append(graph.Nodes, node)
	return true
}

// AddEdge appends an edge. Repeat a pointer to refer to the same route
// twice. Use distinct definitions for parallel edges. See Edge.Net for
// redundant connections.
func (graph *Graph) AddEdge(edge *Edge) {
	graph.Edges = append(graph.Edges, edge)
}
