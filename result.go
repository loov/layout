package layout

// Layout is a computed drawing of a Graph. Nodes, Edges and Clusters are
// index-aligned with the graph's: Nodes[i] is where Graph.Nodes[i] goes.
type Layout struct {
	// Graph is a copy of the laid out graph with its defaults filled in,
	// such as FontSize and the paddings, and with the settings
	// Options.ForText changes. Its Nodes, Edges and Clusters are the
	// caller's own definitions in independent slices. Keep those definitions
	// and the order in Layout.Graph unchanged while using the drawing.
	Graph *Graph

	Nodes    []NodeBox
	Edges    []EdgePath
	Clusters []ClusterBox
	// Junctions are where the trees of nets branch, see Edge.Net, which
	// a schematic marks with a dot: those of all Wires.
	Junctions []Vector
	// Wires are the nets of the graph, see Edge.Net, as drawn: the
	// segments of their edges joined and where they branch.
	Wires []Wire

	// indexes into the slices above, built by layout
	nodeIndex    map[*Node]int
	edgeIndex    map[*Edge]int
	clusterIndex map[*Cluster]int
}

// NodeBox is the computed box of a node.
type NodeBox struct {
	Center Vector
	// Size is the full width and height, including extra outlines.
	Size Vector
	// Shape and FontSize are the node's own, or the graph defaults when
	// unset.
	Shape    Shape
	FontSize Length
	// Label is the text drawn in the node, see Node.DefaultLabel.
	Label string
	// Orientation is how the node is turned, see Node.Turns; its Size
	// and the fields of a record are as turned.
	Orientation Orientation
	// Ports is where the ports of the node are, see Node.Ports, in their
	// order.
	Ports []PortBox
}

// Wire is a net, see Edge.Net, as drawn: the segments of the paths of
// its edges, with the runs along a line that overlap or touch joined,
// and the junctions where three or more runs meet, which a schematic
// marks with a dot.
type Wire struct {
	Net       string
	Segments  [][2]Vector
	Junctions []Vector
	style     *Edge
	plain     [][2]Vector // only for wires with both marked and unmarked edges
}

// EdgePath is the computed path of an edge.
type EdgePath struct {
	Path Path
	// LabelCenter and LabelSize place the label, when the edge has one.
	LabelCenter Vector
	LabelSize   Vector
	// HeadLabelCenter and HeadLabelSize place the head label, and
	// TailLabelCenter and TailLabelSize the tail label, when the edge has
	// them, see Edge.HeadLabel.
	HeadLabelCenter, HeadLabelSize Vector
	TailLabelCenter, TailLabelSize Vector
	// FontSize is the edge's own, or the graph default when unset.
	FontSize Length
	// Merged is the group of edges this one merges with at its start
	// and at its end, see Graph.MergeEdges. Merged edges share the end,
	// and run together to where they turn apart.
	Merged MergeGroups
}

// MergeGroups are the groups of merged edges at the start and at the end
// of an edge; 0 where it merges with none.
type MergeGroups struct{ Start, End int }

// IsZero reports whether the edge merges with none at either end.
func (m MergeGroups) IsZero() bool { return m == MergeGroups{} }

// EdgeLabel is a label of an edge as laid out; Text is "" for a label
// the edge doesn't have.
type EdgeLabel struct {
	Text         string
	Center, Size Vector
}

// Labels returns the label, the head label and the tail label of edge,
// the edge the path is of.
func (path EdgePath) Labels(edge *Edge) [3]EdgeLabel {
	return [3]EdgeLabel{
		{edge.Label, path.LabelCenter, path.LabelSize},
		{edge.HeadLabel, path.HeadLabelCenter, path.HeadLabelSize},
		{edge.TailLabel, path.TailLabelCenter, path.TailLabelSize},
	}
}

// ClusterBox is the computed box of a cluster.
type ClusterBox struct {
	TopLeft, BottomRight Vector
}

// Size returns the width and height of the box.
func (box ClusterBox) Size() Vector { return box.BottomRight.Sub(box.TopLeft) }

// Node returns the box of a node of the graph.
func (l *Layout) Node(node *Node) NodeBox {
	return l.Nodes[find(l.nodeIndex, l.Graph.Nodes, node, func() string { return "node " + node.String() })]
}

// Edge returns the path of the first occurrence of edge.
func (l *Layout) Edge(edge *Edge) EdgePath {
	return l.Edges[find(l.edgeIndex, l.Graph.Edges, edge, func() string { return "edge " + edge.String() })]
}

// Cluster returns the box of a cluster of the graph.
func (l *Layout) Cluster(cluster *Cluster) ClusterBox {
	return l.Clusters[find(l.clusterIndex, l.Graph.Clusters, cluster, func() string { return "cluster " + cluster.ID })]
}

// find returns the index of item, using index when layout built one
func find[T comparable](index map[T]int, items []T, item T, name func() string) int {
	if i, ok := index[item]; ok {
		return i
	}
	if index == nil {
		for i, it := range items {
			if it == item {
				return i
			}
		}
	}
	panic("layout: " + name() + " is not in the graph")
}

// indexOf maps each item to its position; a repeated item maps to the first
func indexOf[T comparable](items []T) map[T]int {
	index := make(map[T]int, len(items))
	for i := len(items) - 1; i >= 0; i-- {
		index[items[i]] = i
	}
	return index
}

// Bounds returns the bounding box of all nodes, clusters, edge paths and
// labels.
func (l *Layout) Bounds() (min, max Vector) {
	b := emptyRect()
	for _, box := range l.Nodes {
		b.add(rect{box.TopLeft(), box.BottomRight()})
	}
	for _, box := range l.Clusters {
		b.add(rect{box.TopLeft, box.BottomRight})
	}
	for i, path := range l.Edges {
		if len(path.Path) == 0 {
			continue
		}
		for _, p := range path.Path {
			b.point(p)
		}
		edge := l.Graph.Edges[i]
		for _, label := range path.Labels(edge) {
			if label.Text != "" {
				b.add(centeredRect(label.Center, label.Size.Scale(0.5)))
			}
		}
	}

	min, max = b.Min, b.Max
	if b.empty() { // nothing to bound
		return Vector{}, Vector{}
	}
	return min, max
}

// area returns the area of the bounding box, see Bounds.
func (l *Layout) area() Length {
	lo, hi := l.Bounds()
	return (hi.X - lo.X) * (hi.Y - lo.Y)
}

// Extent returns the bounding box of the drawing, see Bounds, with the
// top left moved to the origin unless the drawing reaches before it.
func (l *Layout) Extent() (min, max Vector) {
	min, max = l.Bounds()
	if min.X > 0 {
		min.X = 0
	}
	if min.Y > 0 {
		min.Y = 0
	}
	return min, max
}

// Margin returns the room to leave past the right and bottom of Extent:
// the gap between nodes along the ranks, and the gap between ranks across
// them.
func (l *Layout) Margin() Vector {
	if l.Graph.RankDir.Sideways() {
		return Vector{X: l.Graph.RowPadding, Y: l.Graph.NodePadding}
	}
	return Vector{X: l.Graph.NodePadding, Y: l.Graph.RowPadding}
}

// TopLeft returns the top left corner of the box.
func (box NodeBox) TopLeft() Vector { return Vector{box.Left(), box.Top()} }

// BottomRight returns the bottom right corner of the box.
func (box NodeBox) BottomRight() Vector { return Vector{box.Right(), box.Bottom()} }

// TopCenter returns the middle of the top side of the box.
func (box NodeBox) TopCenter() Vector { return Vector{box.Center.X, box.Top()} }

// BottomCenter returns the middle of the bottom side of the box.
func (box NodeBox) BottomCenter() Vector { return Vector{box.Center.X, box.Bottom()} }

// Left returns the x coordinate of the left side of the box.
func (box NodeBox) Left() Length { return box.Center.X - box.Size.X/2 }

// Top returns the y coordinate of the top side of the box.
func (box NodeBox) Top() Length { return box.Center.Y - box.Size.Y/2 }

// Right returns the x coordinate of the right side of the box.
func (box NodeBox) Right() Length { return box.Center.X + box.Size.X/2 }

// Bottom returns the y coordinate of the bottom side of the box.
func (box NodeBox) Bottom() Length { return box.Center.Y + box.Size.Y/2 }

// Boundary returns the point on the outline of the box's shape where the
// ray from the center towards p leaves it.
func (box NodeBox) Boundary(p Vector) Vector { return box.node().Boundary(p) }

// CompassPoint returns the point on the outline of the box's shape at the
// compass direction, or the center for Center and CompassAuto.
func (box NodeBox) CompassPoint(c Compass) Vector { return box.node().CompassPoint(c) }

// Outline returns the corners of the outline of a polygon shape, such as
// Diamond, within the box shrunk by inset on every side, clockwise from
// the top; nil for shapes that are not polygons.
func (box NodeBox) Outline(inset Length) []Vector {
	corners := box.Shape.polygon()
	r := Vector{box.Size.X/2 - inset, box.Size.Y/2 - inset}
	for i, c := range corners {
		corners[i] = Vector{box.Center.X + c.X*r.X, box.Center.Y + c.Y*r.Y}
	}
	return corners
}

// node returns the working node with the box's geometry
func (box NodeBox) node() *lnode {
	return &lnode{Node: Node{Shape: box.Shape}, Center: box.Center, Radius: box.Size.Scale(0.5)}
}
