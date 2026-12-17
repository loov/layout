// Package json writes laid out graphs as plain JSON: node centers and
// sizes, edge paths and label positions, cluster boxes. It is the stable
// coordinate export for tools that draw the graph themselves.
package json

import (
	"encoding/json"
	"io"

	"github.com/loov/layout"
	"github.com/loov/layout/format/internal/export"
)

// Graph is the JSON shape of a laid out graph. The drawing spans Width
// and Height from the top left corner X, Y. Coordinates are kept as laid
// out, so X and Y are 0 unless something lies before the origin, as with
// negative pinned positions.
type Graph struct {
	ID       string    `json:"id,omitempty"`
	Directed bool      `json:"directed"`
	X        float64   `json:"x"`
	Y        float64   `json:"y"`
	Width    float64   `json:"width"`
	Height   float64   `json:"height"`
	Nodes    []Node    `json:"nodes"`
	Edges    []Edge    `json:"edges"`
	Clusters []Cluster `json:"clusters,omitempty"`
	// Junctions are where the trees of nets branch, see
	// layout.Layout.Junctions, as x, y: those of all Wires
	Junctions [][2]float64 `json:"junctions,omitempty"`
	// Wires are the nets as drawn, see layout.Wire
	Wires []Wire `json:"wires,omitempty"`
}

// Port is where a port of a node is, see layout.Port: at X, Y on the
// outline of the node, on its Side as turned, "w", "e", "n" or "s".
type Port struct {
	Name string  `json:"name"`
	Side string  `json:"side"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
}

// Wire is a net as drawn, see layout.Wire: its Segments from x0, y0 to
// x1, y1, with the runs along a line joined, and the Junctions where
// three or more runs meet, as x, y.
type Wire struct {
	Net       string       `json:"net"`
	Segments  [][4]float64 `json:"segments"`
	Junctions [][2]float64 `json:"junctions,omitempty"`
}

// Node is a node with its center at X, Y and its full Width and Height.
// Invisible elements take part in the layout but are not meant to be
// drawn.
type Node struct {
	ID     string  `json:"id"`
	Label  string  `json:"label,omitempty"`
	Shape  string  `json:"shape,omitempty"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	// Turned is how layout turned the node, see layout.Node.Turns: the
	// degrees clockwise, "90", "180" or "270", after mirroring left to
	// right when it starts with "m"; empty when upright
	Turned string `json:"turned,omitempty"`
	// Ports are where the ports of the node are, see layout.Node.Ports
	Ports []Port `json:"ports,omitempty"`

	Invisible bool `json:"invisible,omitempty"`
}

// Edge is an edge drawn through the points of Path. LabelPos is the
// center of the label, when the edge has one.
type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
	// FromPort and ToPort are the fields or ports the ends are at, see
	// layout.Edge.FromField, and Net the net the edge is part of, see
	// layout.Edge.Net
	FromPort string `json:"fromPort,omitempty"`
	ToPort   string `json:"toPort,omitempty"`
	Net      string `json:"net,omitempty"`
	Directed bool   `json:"directed"`
	// ArrowHead and ArrowTail name the markers at the two ends.
	// An empty value draws no marker.
	ArrowHead string       `json:"arrowHead,omitempty"`
	ArrowTail string       `json:"arrowTail,omitempty"`
	Label     string       `json:"label,omitempty"`
	Path      [][2]float64 `json:"path"`
	LabelPos  *[2]float64  `json:"labelPos,omitempty"`
	// HeadLabel and TailLabel are drawn beside the ends, at HeadLabelPos
	// and TailLabelPos, see layout.Edge.HeadLabel
	HeadLabel    string      `json:"headLabel,omitempty"`
	HeadLabelPos *[2]float64 `json:"headLabelPos,omitempty"`
	TailLabel    string      `json:"tailLabel,omitempty"`
	TailLabelPos *[2]float64 `json:"tailLabelPos,omitempty"`

	Invisible bool `json:"invisible,omitempty"`
}

// Cluster is the box drawn around Nodes, given by their IDs. Unlike
// Node, X and Y are the top left corner. Parent is the ID of the
// enclosing cluster, if any.
type Cluster struct {
	ID     string   `json:"id"`
	Label  string   `json:"label,omitempty"`
	Parent string   `json:"parent,omitempty"`
	Nodes  []string `json:"nodes"`
	X      float64  `json:"x"`
	Y      float64  `json:"y"`
	Width  float64  `json:"width"`
	Height float64  `json:"height"`

	Invisible bool `json:"invisible,omitempty"`
}

// Convert builds the JSON shape of a laid out graph.
func Convert(l *layout.Layout) Graph {
	graph := l.Graph
	id := export.NodeIDs(graph.Nodes)
	lo, hi := l.Extent()
	out := Graph{
		ID: graph.ID, Directed: graph.Directed,
		X: float64(lo.X), Y: float64(lo.Y),
		Width:  float64(hi.X + l.Margin().X - lo.X),
		Height: float64(hi.Y + l.Margin().Y - lo.Y),
		Nodes:  []Node{}, Edges: []Edge{},
	}
	for i, node := range graph.Nodes {
		box := l.Nodes[i]
		out.Nodes = append(out.Nodes, Node{
			ID: id(node), Label: export.Label(box.Label), Shape: string(box.Shape),
			X: float64(box.Center.X), Y: float64(box.Center.Y),
			Width: float64(box.Size.X), Height: float64(box.Size.Y),
			Invisible: node.Invisible,
		})
		n := &out.Nodes[len(out.Nodes)-1]
		if box.Orientation != layout.Upright {
			n.Turned = box.Orientation.String()
		}
		for _, p := range box.Ports {
			n.Ports = append(n.Ports, Port{Name: p.Name, Side: string(p.Side), X: float64(p.Pos.X), Y: float64(p.Pos.Y)})
		}
	}

	for i, edge := range graph.Edges {
		at := l.Edges[i]
		e := Edge{From: id(edge.From), To: id(edge.To), Directed: edge.Directed, Label: export.Label(edge.Label), Path: [][2]float64{}, Invisible: edge.Invisible,
			ArrowHead: string(edge.HeadMarker()), ArrowTail: string(edge.ArrowTail),
			FromPort: edge.FromField, ToPort: edge.ToField, Net: edge.Net}
		for _, p := range at.Path {
			e.Path = append(e.Path, [2]float64{float64(p.X), float64(p.Y)})
		}
		if len(at.Path) >= 2 && edge.Label != "" {
			e.LabelPos = &[2]float64{float64(at.LabelCenter.X), float64(at.LabelCenter.Y)}
		}
		if edge.HeadLabel != "" {
			e.HeadLabel = export.Label(edge.HeadLabel)
			if len(at.Path) >= 2 {
				e.HeadLabelPos = &[2]float64{float64(at.HeadLabelCenter.X), float64(at.HeadLabelCenter.Y)}
			}
		}
		if edge.TailLabel != "" {
			e.TailLabel = export.Label(edge.TailLabel)
			if len(at.Path) >= 2 {
				e.TailLabelPos = &[2]float64{float64(at.TailLabelCenter.X), float64(at.TailLabelCenter.Y)}
			}
		}
		out.Edges = append(out.Edges, e)
	}

	for _, p := range l.Junctions {
		out.Junctions = append(out.Junctions, [2]float64{float64(p.X), float64(p.Y)})
	}
	for _, w := range l.Wires {
		wire := Wire{Net: w.Net, Segments: [][4]float64{}}
		for _, s := range w.Segments {
			wire.Segments = append(wire.Segments, [4]float64{float64(s[0].X), float64(s[0].Y), float64(s[1].X), float64(s[1].Y)})
		}
		for _, p := range w.Junctions {
			wire.Junctions = append(wire.Junctions, [2]float64{float64(p.X), float64(p.Y)})
		}
		out.Wires = append(out.Wires, wire)
	}

	clusterID := export.ClusterIDs(graph.Clusters, false)
	for i, cluster := range graph.Clusters {
		box := l.Clusters[i]
		c := Cluster{
			ID: clusterID(cluster), Label: export.Label(cluster.Label), Nodes: []string{}, Invisible: cluster.Invisible,
			X: float64(box.TopLeft.X), Y: float64(box.TopLeft.Y),
			Width:  float64(box.Size().X),
			Height: float64(box.Size().Y),
		}
		if cluster.Parent != nil {
			c.Parent = clusterID(cluster.Parent)
		}
		for _, node := range cluster.Nodes {
			c.Nodes = append(c.Nodes, id(node))
		}
		out.Clusters = append(out.Clusters, c)
	}

	return out
}

// Write writes the laid out graph as indented JSON.
func Write(w io.Writer, l *layout.Layout) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(Convert(l))
}
