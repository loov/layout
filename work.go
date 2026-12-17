package layout

import (
	"slices"
)

// lgraph is the working copy of a Graph that layout computes on, so that
// the caller's graph is never modified. The embedded Graph holds a copy
// of the settings; its node, edge and cluster slices are nil, and the
// fields below hold copies of them instead.
type lgraph struct {
	Graph
	def *Graph

	Nodes    []*lnode
	Edges    []*ledge
	Clusters []*lcluster
	SameRank [][]*lnode
	MinRank  []*lnode
	MaxRank  []*lnode

	// ForText prepares the layout for format/text, see Options.ForText
	ForText bool
	// Pinned means every node has a Pos; layout keeps them
	Pinned bool
	// merged holds the group ids of the edge ends that merge, at the
	// start and the end, see mergeEdges; the components of a graph
	// share it
	merged map[*ledge][2]int
	// stars holds the merge group, see merged, of the edges of a net
	// that start at one port and run one way down the ranks, which run
	// as a tree, see hierComponent.netStars
	stars map[*ledge]int
	// ortho is routing's buffers, see orthoScratch
	ortho orthoScratch
}

// lnode is the working copy of a Node.
type lnode struct {
	Node
	def *Node

	Center Vector
	// Radius is half the size
	Radius Vector
	// pad is the padding layout added to Radius, for extra peripheries
	// and packed edge ends
	pad Vector
	// orient is how the node is turned, see Node.Turns
	orient Orientation
	// body is the half size of a node with ports, without the room for
	// their stubs, and shift where its middle is from the middle of the
	// node with it, both in the drawing's frame, see reserveStubs
	body, shift Vector
}

// reserveHalfHeight grows the node to a half height of at least h, as
// padding
func (node *lnode) reserveHalfHeight(h Length) {
	if len(node.Ports) > 0 {
		return // the ports stay where they are on the node
	}
	if grow := h - node.Radius.Y; grow > 0 {
		node.Radius.Y += grow
		node.pad.Y += grow
	}
}

// ledge is the working copy of an Edge, between working nodes.
type ledge struct {
	Edge
	def *Edge

	From, To    *lnode
	Path        Path
	LabelPos    Vector // center of the label, when Label is set
	LabelRadius Vector // half size of the label
	// the labels at the ends, when HeadLabel and TailLabel are set
	head, tail endLabel
	// flat is set for an edge whose ends are on one rank, loops too, see
	// hierComponent.rank
	flat bool
	lane int // index on the shared route, see reserveLanes
	// turns holds, for an edge along a rank between ports on the sides
	// of its nodes, which segments of its path turn back in the channel
	// below the rank, 1, or above it, -1, see flatPortPath
	turns []int8
}

// labelRect returns the rect of the edge's label
func (edge *ledge) labelRect() rect {
	return centeredRect(edge.LabelPos, edge.LabelRadius)
}

// loop reports whether the edge leaves and reaches the same node
func (edge *ledge) loop() bool { return edge.From == edge.To }

// ported reports whether either end of the edge has a compass port
func (edge *ledge) ported() bool { return edge.FromPort != CompassAuto || edge.ToPort != CompassAuto }

// arcShaped reports whether the edge runs along a rank as an arc of
// three segments, see the flat edges in layout.go
func (edge *ledge) arcShaped() bool {
	return !edge.loop() && edge.flat && len(edge.Path) == 4 && edge.turns == nil
}

// setEnd sets the first point of the edge's path for the start, and the
// last for the end
func (edge *ledge) setEnd(start bool, p Vector) {
	if start {
		edge.Path[0] = p
	} else {
		edge.Path[len(edge.Path)-1] = p
	}
}

// endLabel is a label at an end of an edge: its center and half size
type endLabel struct{ pos, radius Vector }

// mergeGroup returns the group that the start or the end of edge merges
// in, 0 when it doesn't
func (graph *lgraph) mergeGroup(edge *ledge, start bool) int {
	if start {
		return graph.merged[edge][0]
	}
	return graph.merged[edge][1]
}

// lcluster is the working copy of a Cluster, of working nodes.
type lcluster struct {
	Cluster
	def *Cluster

	Nodes  []*lnode
	Parent *lcluster

	TopLeft, BottomRight Vector
}

// rect returns the cluster's box
func (cluster *lcluster) rect() rect { return rect{cluster.TopLeft, cluster.BottomRight} }

// newWorkGraph copies a validated graph for layout.
func newWorkGraph(def *Graph) *lgraph {
	g := &lgraph{Graph: *def, def: def}
	g.Graph.NodeByID = nil
	g.Graph.ResetEdgeIndex()
	g.Graph.Nodes = nil
	g.Graph.Edges = nil
	g.Graph.Clusters = nil
	g.Graph.SameRank = nil
	g.Graph.MinRank = nil
	g.Graph.MaxRank = nil

	nodes := make(map[*Node]*lnode, len(def.Nodes))
	node := func(n *Node) *lnode {
		w := nodes[n]
		if w == nil {
			w = &lnode{Node: *n, def: n, Radius: n.MinSize.Scale(0.5)}
			if n.Pos != nil {
				w.Center = *n.Pos
			}
			nodes[n] = w
		}
		return w
	}

	group := func(defs []*Node) []*lnode {
		var out []*lnode
		for _, n := range defs {
			out = append(out, node(n))
		}
		return out
	}

	g.Nodes = group(def.Nodes)

	for _, e := range def.Edges {
		w := &ledge{Edge: *e, def: e, From: node(e.From), To: node(e.To), Path: slices.Clone(e.Pos)}
		// an end at a port goes on its side, see Port
		if p, ok := e.From.port(e.FromField); ok {
			w.FromPort = p.Side
		}
		if p, ok := e.To.port(e.ToField); ok {
			w.ToPort = p.Side
		}
		if e.LabelPos != nil {
			w.LabelPos = *e.LabelPos
		}

		g.Edges = append(g.Edges, w)
	}

	clusters := make(map[*Cluster]*lcluster, len(def.Clusters))
	for _, c := range def.Clusters {
		if clusters[c] == nil {
			clusters[c] = &lcluster{Cluster: *c, def: c}
		}
		g.Clusters = append(g.Clusters, clusters[c])
	}

	for c, w := range clusters {
		w.Nodes = group(c.Nodes)
		if c.Parent != nil {
			w.Parent = clusters[c.Parent]
		}
	}

	for _, same := range def.SameRank {
		g.SameRank = append(g.SameRank, group(same))
	}
	g.MinRank = group(def.MinRank)
	g.MaxRank = group(def.MaxRank)
	g.Pinned = pinned(def)
	if g.Pinned {
		for _, n := range g.Nodes {
			n.orient = n.Orientation
		}
		for _, e := range g.Edges {
			e.FromPort = e.From.orient.Turn(e.FromPort)
			e.ToPort = e.To.orient.Turn(e.ToPort)
		}
	}
	return g
}

// pinned reports whether every node of the graph has a Pos.
func pinned(graph *Graph) bool {
	for _, node := range graph.Nodes {
		if node.Pos == nil {
			return false
		}
	}
	return len(graph.Nodes) > 0
}

// result returns the computed layout, index-aligned with the caller's
// graph.
func (graph *lgraph) result() *Layout {
	settings := graph.Graph
	def := graph.def
	settings.Nodes = slices.Clone(def.Nodes)
	settings.Edges = slices.Clone(def.Edges)
	settings.Clusters = slices.Clone(def.Clusters)
	settings.SameRank = slices.Clone(def.SameRank)
	settings.MinRank = slices.Clone(def.MinRank)
	settings.MaxRank = slices.Clone(def.MaxRank)

	for i, group := range settings.SameRank {
		settings.SameRank[i] = slices.Clone(group)
	}
	settings.Reindex()
	l := &Layout{
		Graph:        &settings,
		nodeIndex:    indexOf(def.Nodes),
		edgeIndex:    indexOf(def.Edges),
		clusterIndex: indexOf(def.Clusters),
	}
	for _, n := range graph.Nodes {
		l.Nodes = append(l.Nodes, NodeBox{
			Center:   n.Center,
			Size:     n.Radius.Scale(2),
			Shape:    n.Shape,
			FontSize: n.FontSize,
			Label:    n.DefaultLabel(),

			Orientation: n.orient,
		})
	}

	for _, e := range graph.Edges {
		path := EdgePath{Path: e.Path, FontSize: e.FontSize, Merged: MergeGroups{Start: graph.merged[e][0], End: graph.merged[e][1]}}
		if e.Label != "" {
			path.LabelCenter = e.LabelPos
			path.LabelSize = e.LabelRadius.Scale(2)
		}
		if e.HeadLabel != "" {
			path.HeadLabelCenter, path.HeadLabelSize = e.head.pos, e.head.radius.Scale(2)
		}
		if e.TailLabel != "" {
			path.TailLabelCenter, path.TailLabelSize = e.tail.pos, e.tail.radius.Scale(2)
		}
		l.Edges = append(l.Edges, path)
	}

	for _, c := range graph.Clusters {
		l.Clusters = append(l.Clusters, ClusterBox{TopLeft: c.TopLeft, BottomRight: c.BottomRight})
	}
	return l
}

// work returns the working copy of a computed layout, for measuring it.
func (l *Layout) work() *lgraph {
	g := newWorkGraph(l.Graph)
	for i, n := range g.Nodes {
		box := l.Nodes[i]
		n.Center = box.Center
		n.Radius = box.Size.Scale(0.5)
		n.Shape = box.Shape
		n.FontSize = box.FontSize
		n.orient = box.Orientation
	}

	for i, e := range g.Edges {
		path := l.Edges[i]
		if first, ok := l.edgeIndex[e.def]; ok && first != i {
			// A repeated definition contributes to the drawing only once.
			e.Path = nil
			continue
		}
		e.Path = path.Path
		e.LabelPos = path.LabelCenter
		e.LabelRadius = path.LabelSize.Scale(0.5)
		e.head = endLabel{path.HeadLabelCenter, path.HeadLabelSize.Scale(0.5)}
		e.tail = endLabel{path.TailLabelCenter, path.TailLabelSize.Scale(0.5)}
		e.FontSize = path.FontSize
		if !path.Merged.IsZero() {
			if g.merged == nil {
				g.merged = map[*ledge][2]int{}
			}
			g.merged[e] = [2]int{path.Merged.Start, path.Merged.End}
		}
	}

	for i, c := range g.Clusters {
		c.TopLeft, c.BottomRight = l.Clusters[i].TopLeft, l.Clusters[i].BottomRight
	}
	return g
}

// Bounds returns the bounding box of all nodes, clusters, edge paths and
// labels.
func (graph *lgraph) Bounds() (min, max Vector) {
	b := emptyRect()
	for _, node := range graph.Nodes {
		b.add(node.rect())
	}
	for _, cluster := range graph.Clusters {
		b.add(cluster.rect())
	}
	for _, edge := range graph.Edges {
		if len(edge.Path) == 0 {
			continue
		}
		for _, p := range edge.Path {
			b.point(p)
		}
		if edge.Label != "" {
			b.add(edge.labelRect())
		}
		for _, end := range []endLabel{edge.head, edge.tail} {
			if !end.radius.IsZero() {
				b.add(centeredRect(end.pos, end.radius))
			}
		}
	}

	min, max = b.Min, b.Max
	if b.empty() { // nothing to bound
		return Vector{}, Vector{}
	}
	return
}

func (cluster *lcluster) depth() int {
	d := 0
	for c := cluster; c != nil; c = c.Parent {
		d++
	}
	return d
}
