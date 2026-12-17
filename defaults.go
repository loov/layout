package layout

import (
	"github.com/loov/layout/internal/draw"
)

// fontPerLine is the default font size for a line height
const fontPerLine = 14.0 / 16

// assignDefaults fills in unset padding, font and size values on the
// graph, its nodes and edges from the graph defaults. Node sizes are
// estimated from their labels.
func (graph *lgraph) assignDefaults() {
	if graph.LineHeight <= 0 {
		graph.LineHeight = 16 * Point
	}
	if graph.FontSize <= 0 {
		graph.FontSize = graph.LineHeight * fontPerLine
	}
	if graph.NodePadding <= 0 {
		graph.NodePadding = graph.LineHeight
	}
	if graph.RowPadding <= 0 {
		graph.RowPadding = graph.LineHeight
	}
	if graph.EdgePadding <= 0 {
		graph.EdgePadding = 6 * Point
	}

	for _, node := range graph.Nodes {
		if node.Shape == "" {
			node.Shape = graph.Shape
		}
		switch node.Shape {
		case Auto, None, Box, Square, Circle, Ellipse, Record, PointShape, Diamond, Octagon:
		default:
			node.Shape = Box
		}
		tableRecord(graph, node)

		if node.FontSize <= 0 {
			node.FontSize = graph.FontSize
		}

		if node.Shape == PointShape && node.Radius.X <= 0 && node.Radius.Y <= 0 {
			node.Radius = Vector{pointRadius, pointRadius}
		}
		if node.Radius.X <= 0 {
			node.Radius.X = graph.LineHeight
		}
		if node.Radius.Y <= 0 {
			node.Radius.Y = graph.LineHeight
		}
		if !node.FixedSize && node.Shape != PointShape {
			labelRadius := graph.measureLabel(node.DefaultLabel(), node.FontName, node.FontSize)
			labelRadius = labelRadius.Add(labelPad(node.FontSize))
			if node.Shape == Record {
				w, h := draw.RecordSize(node.DefaultLabel(), graph.RankDir.Sideways(), draw.Turn(node.orient), float64(graph.LineHeight), float64(node.FontSize), graph.lineWidth(node.FontName, node.FontSize))
				labelRadius = Vector{Length(w) / 2, Length(h) / 2}
			}
			switch {
			case node.Shape == Diamond && graph.ForText:
				// the cells of the diamond text draws, see draw.DiamondSize
				cols, rows := draw.DiamondSize(draw.PlainLabel(node.DefaultLabel()))
				labelRadius = Vector{Length(cols-1) / 2 * graph.cellWidth(), Length(rows-1) / 2 * graph.LineHeight}
			case node.Shape == Diamond:
				// the text's corners on the slanted sides, padded after
				pad := labelPad(node.FontSize)
				labelRadius = labelRadius.Sub(pad)
				labelRadius = Vector{2*labelRadius.X + pad.X, 2*labelRadius.Y + pad.Y}
			case node.Shape == Octagon && !graph.ForText:
				// the text's corners on the slanted sides, see octagonCut
				const s = 2 / (1 + octagonCut)
				pad := labelPad(node.FontSize)
				labelRadius = labelRadius.Sub(pad)
				labelRadius = Vector{s*labelRadius.X + pad.X, s*labelRadius.Y + pad.Y}
			}

			if node.Radius.X < labelRadius.X {
				node.Radius.X = labelRadius.X
			}
			if node.Radius.Y < labelRadius.Y {
				node.Radius.Y = labelRadius.Y
			}
		}
		if node.Shape == Circle || node.Shape == Square || node.Shape == PointShape {
			// drawn with the larger radius on both axes
			r := max(node.Radius.X, node.Radius.Y)
			node.Radius = Vector{r, r}
		}
		if node.Peripheries > 1 {
			extra := outlines(node)
			node.pad = Vector{extra, extra}
			node.Radius = node.Radius.Add(node.pad)
		}
	}

	for _, edge := range graph.Edges {
		if edge.Weight < epsilon {
			edge.Weight = epsilon
		}
		if edge.MinLen < 1 {
			edge.MinLen = 1
		}
		if edge.FontSize <= 0 {
			edge.FontSize = graph.FontSize
		}
		edge.LabelRadius = graph.labelRadius(edge.Label, edge.FontName, edge.FontSize)
		edge.head.radius = graph.labelRadius(edge.HeadLabel, edge.FontName, edge.FontSize)
		edge.tail.radius = graph.labelRadius(edge.TailLabel, edge.FontName, edge.FontSize)
	}
}

// labelRadius returns the half size of a label of an edge, zero when
// there is none
func (graph *lgraph) labelRadius(label, fontName string, fontSize Length) Vector {
	if label == "" {
		return Vector{}
	}
	return graph.measureLabel(label, fontName, fontSize)
}

// measureLabel returns the half size of a label, a line tall when empty
func (graph *lgraph) measureLabel(label, fontName string, fontSize Length) Vector {
	switch {
	case draw.IsHTMLLabel(label) && graph.ForText:
		// text draws the label's text alone, see draw.PlainLabel
		return graph.textRadius(draw.PlainLabel(label), fontName, fontSize)
	case draw.IsHTMLLabel(label):
		return graph.htmlLabelRadius(label, fontName, fontSize)
	}
	return graph.textRadius(label, fontName, fontSize)
}
