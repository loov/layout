// Package graphml reads and writes graphs as GraphML, writing the yFiles
// extensions needed for yEd to show labels.
package graphml

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"slices"
	"strconv"

	"github.com/loov/layout"
	"github.com/loov/layout/format/internal/export"
	"github.com/loov/layout/internal/draw"
)

// The ids of the keys Write declares and Convert fills in
const (
	keyNodeLabel    = "d0"
	keyNodeShape    = "d1"
	keyNodeTooltip  = "d2"
	keyEdgeLabel    = "d3"
	keyEdgeTooltip  = "d4"
	keyNodeGraphics = "d5"
	keyEdgeGraphics = "d6"
	keySide         = "d7"
	keyOffset       = "d8"
	keyStub         = "d9"
)

// Write encodes the graphs as a single GraphML document.
func Write(out io.Writer, graphs ...*layout.Graph) error {
	file := NewFile()
	for _, graph := range graphs {
		file.Graphs = append(file.Graphs, Convert(graph))
	}

	file.Key = []Key{
		{For: "node", ID: keyNodeLabel, AttrName: "label", AttrType: "string"},
		{For: "node", ID: keyNodeShape, AttrName: "shape", AttrType: "string"},
		{For: "node", ID: keyNodeTooltip, AttrName: "tooltip", AttrType: "string"},
		{For: "edge", ID: keyEdgeLabel, AttrName: "label", AttrType: "string"},
		{For: "edge", ID: keyEdgeTooltip, AttrName: "tooltip", AttrType: "string"},

		{For: "node", ID: keyNodeGraphics, YFilesType: "nodegraphics"},
		{For: "edge", ID: keyEdgeGraphics, YFilesType: "edgegraphics"},
	}

	for _, g := range graphs {
		if slices.ContainsFunc(g.Nodes, func(n *layout.Node) bool { return len(n.Ports) > 0 }) {
			file.Key = append(file.Key,
				Key{For: "port", ID: keySide, AttrName: "side", AttrType: "string"},
				Key{For: "port", ID: keyOffset, AttrName: "offset", AttrType: "double"},
				Key{For: "port", ID: keyStub, AttrName: "stub", AttrType: "double"})
			break
		}
	}

	enc := xml.NewEncoder(out)
	enc.Indent("", "\t")
	return enc.Encode(file)
}

// Convert translates a layout graph into its GraphML representation.
func Convert(graph *layout.Graph) *Graph {
	out := &Graph{}
	out.ID = graph.ID
	if graph.Directed {
		out.EdgeDefault = Directed
	} else {
		out.EdgeDefault = Undirected
	}

	id := export.NodeIDs(graph.Nodes)
	for _, node := range graph.Nodes {
		outnode := Node{}
		outnode.ID = id(node)
		shape := node.Shape
		if shape == layout.Auto {
			shape = graph.Shape
		}
		label := export.Label(node.DefaultLabel())
		if shape == layout.PointShape {
			label = ""
		}
		outnode.Attrs = append(outnode.Attrs, Attr{keyNodeLabel, escapeText(label)})
		addAttr(&outnode.Attrs, keyNodeShape, string(shape))
		addAttr(&outnode.Attrs, keyNodeTooltip, node.Tooltip)
		addYedAttr(&outnode.Attrs, keyNodeGraphics, "y:ShapeNode", "y:NodeLabel", label)
		for _, p := range node.Ports {
			port := Port{Name: p.Name}
			addAttr(&port.Attrs, keySide, string(p.Side))
			addAttr(&port.Attrs, keyOffset, strconv.FormatFloat(float64(p.Offset), 'g', -1, 64))
			if p.Stub != 0 {
				addAttr(&port.Attrs, keyStub, strconv.FormatFloat(float64(p.Stub), 'g', -1, 64))
			}
			outnode.Port = append(outnode.Port, port)
		}
		if shape == layout.Record {
			for _, name := range draw.ParseRecord(label, false).PortNames() {
				outnode.Port = append(outnode.Port, Port{Name: name})
			}
		}
		out.Node = append(out.Node, outnode)
	}

	for _, edge := range graph.Edges {
		outedge := Edge{}
		outedge.Source = id(edge.From)
		outedge.Target = id(edge.To)
		outedge.SourcePort, outedge.TargetPort = edge.FromField, edge.ToField
		if directed := edgeDirected(edge); directed != graph.Directed {
			outedge.Directed = &directed
		}
		addAttr(&outedge.Attrs, keyEdgeLabel, export.Label(edge.Label))
		addAttr(&outedge.Attrs, keyEdgeTooltip, edge.Tooltip)
		addYedAttr(&outedge.Attrs, keyEdgeGraphics, "y:PolyLineEdge", "y:EdgeLabel", export.Label(edge.Label))
		out.Edge = append(out.Edge, outedge)
	}

	return out
}

// edgeDirected reports whether an edge is drawn directed: an arrow at the
// head only, as with dot's dir=forward, makes it directed and no arrows
// make it undirected. Arrows at the tail cannot be told apart in GraphML
// and keep Edge.Directed.
func edgeDirected(edge *layout.Edge) bool {
	if edge.ArrowTail.Drawn() {
		return edge.Directed
	}
	return edge.HeadMarker().Drawn()
}

func addAttr(attrs *[]Attr, key, value string) {
	if value == "" {
		return
	}
	*attrs = append(*attrs, Attr{key, escapeText(value)})
}

func addYedAttr(attrs *[]Attr, key, shape, label, value string) {
	if value == "" {
		return
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "<%s><%s>", shape, label)
	if err := xml.EscapeText(&buf, []byte(value)); err != nil {
		// this shouldn't ever happen
		panic(err)
	}
	fmt.Fprintf(&buf, "</%s></%s>", label, shape)
	*attrs = append(*attrs, Attr{key, buf.Bytes()})
}

func escapeText(s string) []byte {
	if s == "" {
		return []byte{}
	}

	var buf bytes.Buffer
	if err := xml.EscapeText(&buf, []byte(s)); err != nil {
		// this shouldn't ever happen
		panic(err)
	}
	return buf.Bytes()
}
