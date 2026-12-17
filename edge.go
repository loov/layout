package layout

// Edge connects two nodes. Layout leaves it unchanged; the computed path
// is in Layout.Edges.
type Edge struct {
	Directed bool
	From, To *Node
	Weight   float64
	// MinLen is the minimum number of ranks the edge must span in a
	// hierarchical layout; 0 uses the default of 1.
	MinLen int

	// FromPort and ToPort pin the edge ends to compass points on the nodes
	FromPort, ToPort Compass
	// FromField and ToField attach the edge ends to fields of record
	// nodes, by the names of their ports, such as f1 for "<f1> text":
	// an end goes on the side of the node facing the other end, across
	// from the middle of the field. With FromPort or ToPort set too, the
	// end goes on the side of the node that the compass point names
	// instead, in the drawing's directions whatever the RankDir: North,
	// NorthEast and NorthWest the top, South and the like the bottom,
	// West the left and East the right. An end on a side facing away
	// from the other end leaves the node there and runs around it. A
	// field the node doesn't have, or a node that isn't a record, leaves
	// the end free. A name of a port of the node, see Node.Ports, puts
	// the end at the port, on its side whatever FromPort or ToPort say.
	FromField, ToField string
	// Net makes the edge one of the edges of a connection among several
	// ports, a net of a schematic, which orthogonal splines draw as a
	// tree: the edges with the same Net that start at the same port, the
	// same node, field and compass point, run as one line, which branches
	// off to their ends, with a dot where it branches, see
	// Layout.Junctions. Edges to the same port draw once. Ports that edges
	// of nets join are one wire whatever their Net. A named field or
	// port is one terminal from any side. Without a name, each compass
	// point is a separate terminal. An explicit pinned path keeps its
	// terminal names even without geometry for them. An edge between ports
	// that the edges before it already join, a repeated one too, is left
	// out of layout with no Path, as its wire would run twice. Edges along a rank and labels
	// stay apart.
	Net string
	// ArrowHead and ArrowTail select the markers at the To and From ends
	ArrowHead, ArrowTail Arrow

	Tooltip string

	Label     string
	FontName  string
	FontSize  Length
	FontColor Color
	// HeadLabel and TailLabel are drawn beside the To and From ends, just
	// past the nodes, in the font of Label, like Graphviz headlabel and
	// taillabel
	HeadLabel, TailLabel string

	LineWidth Length
	LineColor Color
	LineStyle LineStyle
	// Invisible keeps the edge in the layout but leaves it out of the
	// drawing, like Graphviz style=invis.
	Invisible bool

	// Pos and LabelPos are the path and label center an edge keeps in a
	// pinned graph, see Node.Pos.
	Pos      Path
	LabelPos *Vector
	// HeadLabelPos and TailLabelPos pin the end labels in positioned graphs.
	HeadLabelPos, TailLabelPos *Vector
}

// NewEdge creates an edge from one node to another with default styling.
func NewEdge(from, to *Node) *Edge {
	edge := &Edge{}
	edge.From = from
	edge.To = to
	edge.Weight = 1.0
	edge.LineWidth = Point
	return edge
}

func (edge *Edge) hasLabel() bool {
	return edge.Label != "" || edge.HeadLabel != "" || edge.TailLabel != ""
}

// HeadMarker returns the marker at the head of the edge: ArrowHead, or
// ArrowNormal for a directed edge that leaves it unset.
func (edge *Edge) HeadMarker() Arrow {
	if edge.ArrowHead == ArrowDefault && edge.Directed {
		return ArrowNormal
	}
	return edge.ArrowHead
}

// String returns the edge as "from->to".
func (edge *Edge) String() string {
	return edge.From.String() + "->" + edge.To.String()
}
