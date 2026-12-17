package dot

import (
	"fmt"
	"io"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/loov/layout"
	"github.com/loov/layout/format/internal/export"
	"github.com/loov/layout/internal/draw"
)

// Write writes the laid out graphs as dot, one after another: nodes
// carry pos, width and height, edges carry pos with cubic controls for
// their paths. Labels, colors, line styles, ports and clusters are kept.
// The output can be rendered by Graphviz with "neato -n2".
//
// Coordinates are in points with the y axis pointing up, as in Graphviz.
// Write saves the positioned drawing. Rank constraints, original minimum
// sizes and the choice of allowed turns are lost. Graphviz ignores the
// custom turned attribute that this package uses for record orientation.
func Write(w io.Writer, layouts ...*layout.Layout) error {
	for _, l := range layouts {
		if err := writeGraph(w, l); err != nil {
			return err
		}
	}
	return nil
}

// writeGraph writes one laid out graph, see Write
func writeGraph(w io.Writer, l *layout.Layout) error {
	graph := l.Graph
	nodeID := export.NodeIDs(graph.Nodes)
	clusterID := export.ClusterIDs(graph.Clusters, true)
	var err error
	write := func(format string, args ...any) {
		if err == nil {
			_, err = fmt.Fprintf(w, format, args...)
		}
	}

	// the drawing starts at the origin unless it reaches before it
	lo, hi := l.Extent()

	// mirroring within the bounding box keeps coordinates in place
	flipY := func(v layout.Vector) layout.Vector { return layout.Vector{X: v.X, Y: lo.Y + hi.Y - v.Y} }
	pt := func(v layout.Vector) string {
		v = flipY(v)
		return strconv.FormatFloat(float64(v.X), 'f', -1, 64) + "," + strconv.FormatFloat(float64(v.Y), 'f', -1, 64)
	}
	inches := func(l layout.Length) string { return strconv.FormatFloat(float64(l)/layout.Inch, 'f', -1, 64) }

	kind := "graph"
	arrow := "--"
	if graph.Directed {
		kind = "digraph"
		arrow = "->"
	}
	if graph.ID != "" {
		write("%s %s {\n", kind, quote(graph.ID))
	} else {
		write("%s {\n", kind)
	}
	if graph.RankDir != layout.TopToBottom {
		write("\trankdir=%s;\n", graph.RankDir)
	}
	if graph.Splines != "" {
		write("\tsplines=%s;\n", quote(string(graph.Splines)))
	}
	if graph.Background != nil {
		write("\tbgcolor=%s;\n", colorID(graph.Background))
	}
	write("\tbb=\"%s,%s\";\n", pt(layout.Vector{X: lo.X, Y: hi.Y}), pt(layout.Vector{X: hi.X, Y: lo.Y}))
	textAttrs := func(attrs []string, font string, size layout.Length, tooltip string) []string {
		if font != "" {
			attrs = append(attrs, "fontname="+quote(font))
		}
		if size > 0 {
			attrs = append(attrs, "fontsize="+strconv.FormatFloat(float64(size), 'g', -1, 64))
		}
		if tooltip != "" {
			attrs = append(attrs, "tooltip="+quote(tooltip))
		}
		return attrs
	}
	for i, node := range graph.Nodes {
		box := l.Nodes[i]
		extra := layout.Length(max(0, node.Peripheries-1)) * draw.PeripheryGap * 2
		attrs := []string{
			"pos=" + quote(pt(box.Center)),
			"width=" + inches(box.Size.X-extra),
			"height=" + inches(box.Size.Y-extra),
		}
		attrs = textAttrs(attrs, node.FontName, node.FontSize, node.Tooltip)
		if node.Image != "" {
			attrs = append(attrs, "image="+quote(node.Image))
		}
		if node.FixedSize {
			attrs = append(attrs, "fixedsize=true")
		}
		shape := box.Shape
		if shape == layout.Record && draw.IsHTMLLabel(node.Label) {
			// The reader treats shape=record as record syntax even for HTML.
			if _, table := draw.TableRecord(node.Label, false); table {
				shape = node.Shape
				if shape == layout.Record {
					shape = layout.Auto
				}
			}
		}
		if nodeID(node) != node.ID && node.Label == "" && !node.NoLabel {
			attrs = append(attrs, "label="+quote(node.DefaultLabel()))
		} else if node.Label != "" || node.NoLabel {
			label := labelID(node.Label)
			if shape == layout.Record {
				label = quote(node.Label)
			}
			attrs = append(attrs, "label="+label)
		}
		if shape != layout.Auto {
			attrs = append(attrs, "shape="+quote(string(shape)))
		}
		if len(node.Ports) > 0 {
			var ports []string
			for _, p := range node.Ports {
				s := url.QueryEscape(p.Name) + ":" + string(p.Side) + ":" + strconv.FormatFloat(float64(p.Offset), 'g', -1, 64)
				if p.Stub != 0 {
					s += ":stub=" + strconv.FormatFloat(float64(p.Stub), 'g', -1, 64)
				}
				ports = append(ports, s)
			}
			attrs = append(attrs, "layoutports="+quote(strings.Join(ports, ", ")))
		}
		if node.Peripheries > 1 {
			attrs = append(attrs, fmt.Sprintf("peripheries=%d", node.Peripheries))
		}
		if box.Orientation != layout.Upright {
			// not Graphviz's: how layout turned the node, see
			// layout.NodeBox.Orientation
			attrs = append(attrs, "turned="+quote(box.Orientation.String()))
		}
		if node.FillColor != nil {
			attrs = append(attrs, "fillcolor="+colorID(node.FillColor))
		}
		attrs = append(attrs, lineAttrs(node.LineColor, node.FontColor, node.LineWidth, node.LineStyle, node.FillColor != nil, node.Invisible)...)
		write("\t%s [%s];\n", quote(nodeID(node)), strings.Join(attrs, ", "))
	}

	for i, edge := range graph.Edges {
		at := l.Edges[i]
		attrs := textAttrs(nil, edge.FontName, edge.FontSize, edge.Tooltip)
		if edge.MinLen > 0 {
			attrs = append(attrs, "minlen="+strconv.Itoa(edge.MinLen))
		}
		head, tail := edge.HeadMarker(), edge.ArrowTail
		hasHead, hasTail := head.Drawn(), tail.Drawn()
		if len(at.Path) >= 2 {
			// Graphviz ends the spline at the arrow base and gives the tip
			// separately with "s," and "e,".
			path := slices.Clone(at.Path)
			var ends []string
			if hasTail {
				ends = append(ends, "s,"+pt(path[0]))
				path[0] = arrowBase(path[0], path[1])
			}
			if hasHead {
				n := len(path) - 1
				ends = append(ends, "e,"+pt(path[n]))
				path[n] = arrowBase(path[n], path[n-1])
			}

			// Graphviz expects 3n+1 cubic Bezier control points. Repeating
			// each segment's ends represents the polyline without bending it.
			points := append(ends, pt(path[0]))
			for a, b := range path.Segments() {
				points = append(points, pt(a), pt(b), pt(b))
			}
			attrs = append(attrs, "pos="+quote(strings.Join(points, " ")))
		}
		dir := "none"
		switch {
		case hasHead && hasTail:
			dir = "both"
		case hasHead:
			dir = "forward"
		case hasTail:
			dir = "back"
		}

		defaultDir := "none"
		if graph.Directed {
			defaultDir = "forward"
		}
		if dir != defaultDir {
			attrs = append(attrs, "dir="+dir)
		}
		if hasHead && head != layout.ArrowNormal {
			attrs = append(attrs, "arrowhead="+quote(string(head)))
		}
		if hasTail && tail != layout.ArrowNormal {
			attrs = append(attrs, "arrowtail="+quote(string(tail)))
		}
		if edge.Label != "" {
			attrs = append(attrs, "label="+labelID(edge.Label))
			if len(at.Path) >= 2 {
				attrs = append(attrs, "lp="+quote(pt(at.LabelCenter)))
			}
		}
		if edge.HeadLabel != "" {
			attrs = append(attrs, "headlabel="+labelID(edge.HeadLabel))
			if len(at.Path) >= 2 {
				attrs = append(attrs, "head_lp="+quote(pt(at.HeadLabelCenter)))
			}
		}
		if edge.TailLabel != "" {
			attrs = append(attrs, "taillabel="+labelID(edge.TailLabel))
			if len(at.Path) >= 2 {
				attrs = append(attrs, "tail_lp="+quote(pt(at.TailLabelCenter)))
			}
		}
		if edge.Net != "" {
			attrs = append(attrs, "net="+quote(edge.Net))
		}
		if edge.Weight != 1 {
			attrs = append(attrs, "weight="+strconv.FormatFloat(edge.Weight, 'g', -1, 64))
		}
		attrs = appendPort(attrs, "tailport", edge.From, edge.FromField, edge.FromPort)
		attrs = appendPort(attrs, "headport", edge.To, edge.ToField, edge.ToPort)
		attrs = append(attrs, lineAttrs(edge.LineColor, edge.FontColor, edge.LineWidth, edge.LineStyle, false, edge.Invisible)...)
		if len(attrs) == 0 {
			write("\t%s %s %s;\n", quote(nodeID(edge.From)), arrow, quote(nodeID(edge.To)))
			continue
		}
		write("\t%s %s %s [%s];\n", quote(nodeID(edge.From)), arrow, quote(nodeID(edge.To)), strings.Join(attrs, ", "))
	}

	var writeCluster func(cluster *layout.Cluster, indent string)
	writeCluster = func(cluster *layout.Cluster, indent string) {
		// Graphviz draws only subgraphs named cluster* as clusters
		id := clusterID(cluster)
		write("%ssubgraph %s {\n", indent, quote(id))
		if cluster.Label != "" {
			write("%s\tlabel=%s;\n", indent, labelID(cluster.Label))
		}
		if cluster.LineColor != nil {
			write("%s\tcolor=%s;\n", indent, colorID(cluster.LineColor))
		}
		if cluster.FillColor != nil {
			write("%s\tbgcolor=%s;\n", indent, colorID(cluster.FillColor))
		}
		if cluster.Invisible {
			write("%s\tstyle=invis;\n", indent)
		}
		for _, inner := range graph.Clusters {
			if inner.Parent == cluster {
				writeCluster(inner, indent+"\t")
			}
		}
		for _, node := range cluster.Nodes {
			write("%s\t%s;\n", indent, quote(nodeID(node)))
		}
		write("%s}\n", indent)
	}

	for _, cluster := range graph.Clusters {
		if cluster.Parent == nil {
			writeCluster(cluster, "\t")
		}
	}
	write("}\n")
	return err
}

// lineAttrs returns the color, fontcolor, penwidth and style attributes
// of a node or edge; filled and invisible add the filled and invis styles
func lineAttrs(line, font layout.Color, width layout.Length, style layout.LineStyle, filled, invisible bool) []string {
	var attrs, styles []string
	if line != nil {
		attrs = append(attrs, "color="+colorID(line))
	}
	if font != nil {
		attrs = append(attrs, "fontcolor="+colorID(font))
	}
	if width != layout.Point {
		attrs = append(attrs, "penwidth="+strconv.FormatFloat(float64(width/layout.Point), 'g', -1, 64))
	}
	if filled {
		styles = append(styles, "filled")
	}
	if style != layout.Solid {
		styles = append(styles, string(style))
	}
	if invisible {
		styles = append(styles, "invis")
	}
	if len(styles) > 0 {
		attrs = append(attrs, "style="+quote(strings.Join(styles, ",")))
	}
	return attrs
}

// colorID returns color as a quoted "#rrggbb" or "#rrggbbaa"
func colorID(color layout.Color) string {
	r, g, b, a := color.RGBA8()
	if a == 0xFF {
		return fmt.Sprintf(`"#%02x%02x%02x"`, r, g, b)
	}
	return fmt.Sprintf(`"#%02x%02x%02x%02x"`, r, g, b, a)
}

// appendPort keeps layout-only names out of Graphviz port attributes.
func appendPort(attrs []string, key string, node *layout.Node, field string, side layout.Compass) []string {
	if field == "" && side == layout.CompassAuto {
		return attrs
	}
	if field == "" {
		// A bare compass point can also name a field. Give the reader
		// an explicit empty field while keeping the native direction.
		attrs = append(attrs, key+"="+quote(string(side)))
		if len(node.Ports) > 0 || strings.Contains(node.Label, "<") {
			attrs = append(attrs, "layout"+key+"="+quote(":"+string(side)))
		}
		return attrs
	}
	if strings.Contains(field, ":") || slices.ContainsFunc(node.Ports, func(p layout.Port) bool { return p.Name == field }) {
		key = "layout" + key
		field = url.QueryEscape(field)
	}
	if side != layout.CompassAuto {
		field += ":" + string(side)
	}
	return append(attrs, key+"="+quote(field))
}

// labelID returns a label as a dot HTML string when it is HTML-like with
// nesting angle brackets, which keep it in one piece, and quoted otherwise
func labelID(label string) string {
	if !draw.IsHTMLLabel(label) {
		return quote(label)
	}
	depth := 0
	for i, c := range label {
		switch c {
		case '<':
			depth++
		case '>':
			depth--
			if depth == 0 && i != len(label)-1 {
				return quote(label)
			}
		}
	}

	if depth != 0 {
		return quote(label)
	}
	return label
}

// arrowLength is the Graphviz arrow length at the default arrowsize.
const arrowLength = 10 * layout.Point

// arrowBase returns where an arrow with its tip at tip ends, moving toward
// next by the arrow length but at most halfway, so both ends fit.
func arrowBase(tip, next layout.Vector) layout.Vector {
	d := next.Sub(tip)
	n := d.Len()
	if n == 0 {
		return tip
	}
	t := min(arrowLength/n, 0.5)
	return tip.Add(d.Scale(t))
}

// quote returns s as a dot string literal, with the marks of where lines
// go as the escapes they come from, see draw.Lines
func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`,
		draw.LeftMark+"\n", `\l`, draw.RightMark+"\n", `\r`, draw.LeftMark, `\l`, draw.RightMark, `\r`,
		"\n", `\n`).Replace(s) + `"`
}
