// Package svg writes laid out graphs as SVG images.
package svg

import (
	"cmp"
	"fmt"
	stdhtml "html"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/loov/layout"
	"github.com/loov/layout/internal/draw"
	"golang.org/x/net/html"
)

// writer accumulates output and the first error encountered
type writer struct {
	w   io.Writer
	err error
}

// erred reports whether a write has failed
func (svg *writer) erred() bool { return svg.err != nil }

func (svg *writer) write(format string, args ...any) {
	if svg.erred() {
		return
	}
	_, svg.err = fmt.Fprintf(svg.w, format, args...)
}

func (svg *writer) start(left, top, right, bottom layout.Length) {
	svg.write("<svg xmlns='http://www.w3.org/2000/svg' width='%v' height='%v'", right-left, bottom-top)
	if left != 0 || top != 0 { // content at negative coordinates needs a shifted viewport
		svg.write(" viewBox='%v %v %v %v'", left, top, right-left, bottom-top)
	}
	svg.write(">")
}

func (svg *writer) finish() {
	svg.write("</svg>\n")
}

func (svg *writer) writeStyle() {
	svg.write(`
	<style type="text/css"><![CDATA[
		.edge { fill: none; }
	]]></style>`)
}

func (svg *writer) startG()  { svg.write("<g>") }
func (svg *writer) finishG() { svg.write("</g>") }

func (svg *writer) writeDefs() {
	svg.write(`
	<defs>
		<marker id="normal" markerWidth="10" markerHeight="8" refX="9" refY="4" orient="auto-start-reverse" markerUnits="userSpaceOnUse">
	      <path d="M0,0 L0,8 L10,4 z" fill="context-stroke" />
	    </marker>
		<marker id="vee" markerWidth="10" markerHeight="8" refX="9" refY="4" orient="auto-start-reverse" markerUnits="userSpaceOnUse">
	      <path d="M0,0 L10,4 L0,8 L3,4 z" fill="context-stroke" />
	    </marker>
		<marker id="dot" markerWidth="8" markerHeight="8" refX="7" refY="4" orient="auto-start-reverse" markerUnits="userSpaceOnUse">
	      <circle cx="4" cy="4" r="3.5" fill="context-stroke" />
	    </marker>
		<marker id="odot" markerWidth="8" markerHeight="8" refX="7" refY="4" orient="auto-start-reverse" markerUnits="userSpaceOnUse">
	      <circle cx="4" cy="4" r="3" fill="white" stroke="context-stroke" />
	    </marker>
	</defs>`)
}

// colortext returns color as #RRGGBB, or as rgba() when translucent
func colortext(color layout.Color) string {
	const hex = "0123456789ABCDEF"
	r, g, b, a := color.RGBA8()
	if a == 0 {
		return "none"
	}
	if a != 0xFF {
		return fmt.Sprintf("rgba(%d,%d,%d,%.3g)", r, g, b, float64(a)/0xFF)
	}
	return string([]byte{
		'#',
		hex[r>>4], hex[r&0xF],
		hex[g>>4], hex[g&0xF],
		hex[b>>4], hex[b&0xF],
	})
}

func dkcolor(color layout.Color) string {
	if color == nil {
		return "#000000"
	}
	return colortext(color)
}

func ltcolor(color layout.Color) string {
	if color == nil {
		return "#FFFFFF"
	}
	return colortext(color)
}

func vec(x, y layout.Length) string {
	return strconv.FormatFloat(float64(x), 'f', -1, 32) + "," +
		strconv.FormatFloat(float64(y), 'f', -1, 32) + " "
}

// roundedPath draws the path as straight segments with rounded corners,
// cut at most radius away from the vertex (less if the adjacent segments
// are short). Each corner is two cubic curves meeting on its bisector,
// where a quadratic curve with the vertex as control point would pass.
// Their outer control points lie on the segments, so the curvature ramps
// up from zero instead of jumping where the straight line ends, as an
// Euler spiral does (Levien, "From Spiral to Spline", 2009).
func roundedPath(path layout.Path, radius, maxDeviation layout.Length) string {
	var line strings.Builder
	line.WriteString("M" + vec(path[0].X, path[0].Y))

	// point at distance d from a towards b
	towards := func(a, b layout.Vector, d layout.Length) layout.Vector {
		l := b.Sub(a).Len()
		if l == 0 {
			return a
		}
		return layout.Vector{X: a.X + (b.X-a.X)*d/l, Y: a.Y + (b.Y-a.Y)*d/l}
	}

	for i := 1; i+1 < len(path); i++ {
		prev, p, next := path[i-1], path[i], path[i+1]
		if radius <= 0 {
			line.WriteString("L" + vec(p.X, p.Y))
			continue
		}
		r := layout.Length(draw.CornerRadius(drawPoint(prev), drawPoint(p), drawPoint(next), float64(radius), float64(maxDeviation)))
		if a, b := p.Sub(prev), next.Sub(p); r <= 0 || a.Cross(b).Abs() <= 1e-3*a.Len()*b.Len() {
			line.WriteString("L" + vec(p.X, p.Y)) // no corner to round
			continue
		}
		in, out := towards(p, prev, r), towards(p, next, r)
		mid := layout.Vector{X: (in.X + 2*p.X + out.X) / 4, Y: (in.Y + 2*p.Y + out.Y) / 4}
		// the inner control points at r/2 make both halves meet mid
		// parallel to the chord from in to out, mirrored, so curvature
		// is continuous there too
		line.WriteString("L" + vec(in.X, in.Y))
		a1, a2 := towards(p, prev, 3*r/4), towards(p, prev, r/2)
		b1, b2 := towards(p, next, r/2), towards(p, next, 3*r/4)
		line.WriteString("C" + vec(a1.X, a1.Y) + vec(a2.X, a2.Y) + vec(mid.X, mid.Y))
		line.WriteString("C" + vec(b1.X, b1.Y) + vec(b2.X, b2.Y) + vec(out.X, out.Y))
	}

	last := path[len(path)-1]
	line.WriteString("L" + vec(last.X, last.Y))
	return line.String()
}

// markerID returns the marker definition for an arrow style, or "" for
// none; styles without a marker of their own draw a normal arrowhead
func markerID(arrow layout.Arrow) string {
	if !arrow.Drawn() {
		return ""
	}
	switch arrow {
	case layout.ArrowVee, layout.ArrowDot, layout.ArrowODot:
		return string(arrow)
	}

	return string(layout.ArrowNormal)
}

// drawPoint converts v for the draw package
func drawPoint(v layout.Vector) draw.Point { return draw.Point{X: float64(v.X), Y: float64(v.Y)} }

// layoutRecord computes the record fields of a node, measuring text as
// the layout did
func layoutRecord(graph *layout.Graph, node *layout.Node, box layout.NodeBox) *draw.Record {
	var lineWidth func(string) float64
	if graph.MeasureText != nil {
		lineWidth = func(line string) float64 { return float64(graph.MeasureText(line, node.FontName, box.FontSize)) }
	}
	sideways := graph.RankDir.Sideways()
	return draw.LayoutRecord(box.Label, sideways, draw.Turn(box.Orientation), float64(box.Size.X), float64(box.Size.Y), float64(graph.LineHeight), float64(box.FontSize), lineWidth)
}

// writeRecord draws record fields: separators between sub-fields and
// centered text in leaf fields
func (svg *writer) writeRecord(graph *layout.Graph, node *layout.Node, box layout.NodeBox, rec *draw.Record, origin layout.Vector) {
	if rec.Leaf() {
		x, y := rec.Center()
		center := origin.Add(layout.Vector{X: layout.Length(x), Y: layout.Length(y)})
		half := layout.Length(rec.Width()) / 2
		svg.writeText(graph, rec.Text, center, half, box.FontSize, node.FontName, node.FontColor)
		return
	}
	for i, field := range rec.Fields {
		if i > 0 {
			var a, b layout.Vector
			if rec.Vertical {
				a = layout.Vector{X: layout.Length(rec.X0), Y: layout.Length(field.Y0)}
				b = layout.Vector{X: layout.Length(rec.X1), Y: layout.Length(field.Y0)}
			} else {
				a = layout.Vector{X: layout.Length(field.X0), Y: layout.Length(rec.Y0)}
				b = layout.Vector{X: layout.Length(field.X0), Y: layout.Length(rec.Y1)}
			}
			svg.write("<line x1='%v' y1='%v' x2='%v' y2='%v' stroke='%v' stroke-width='%v'/>",
				origin.X+a.X, origin.Y+a.Y, origin.X+b.X, origin.Y+b.Y, dkcolor(node.LineColor), node.LineWidth)
		}
		svg.writeRecord(graph, node, box, field, origin)
	}
}

// writeText writes multi-line text around center: a line centered on it,
// or against the left or right side of a box half wide, a font size in,
// see draw.Lines
func (svg *writer) writeText(graph *layout.Graph, text string, center layout.Vector, half, fontSize layout.Length, fontName string, color layout.Color) {
	lines := draw.Lines(text)
	top := center.Y - graph.LineHeight*layout.Length(len(lines))*0.5
	top += graph.LineHeight * 0.5
	inset := max(half-cmp.Or(fontSize, graph.FontSize)*0.5, 0)
	for _, line := range lines {
		anchor, x := "middle", center.X
		switch line.Align {
		case draw.Left:
			anchor, x = "start", center.X-inset
		case draw.Right:
			anchor, x = "end", center.X+inset
		}

		svg.write("<text text-anchor='%v' alignment-baseline='middle' x='%v' y='%v'", anchor, x, top)
		if fontSize != 0 {
			svg.write(" font-size='%v'", fontSize)
		}
		if fontName != "" {
			svg.write(" font-family='%v'", escapeString(fontName))
		}
		svg.write(" fill='%v'", dkcolor(color))
		svg.write(">")
		for _, span := range draw.Spans(line.Text) {
			svg.writeSpan(span)
		}
		svg.write("</text>\n")
		top += graph.LineHeight
	}
}

// writeSpan writes text in its style, see draw.Style
func (svg *writer) writeSpan(span draw.Span) {
	var attrs []string
	if span.Style.Bold {
		attrs = append(attrs, "font-weight='bold'")
	}
	if span.Style.Italic {
		attrs = append(attrs, "font-style='italic'")
	}
	var lines []string
	if span.Style.Underline {
		lines = append(lines, "underline")
	}
	if span.Style.Strike {
		lines = append(lines, "line-through")
	}
	if len(lines) > 0 {
		attrs = append(attrs, "text-decoration='"+strings.Join(lines, " ")+"'")
	}
	if color, ok := layout.ParseColor(span.Style.Color); ok {
		attrs = append(attrs, "fill='"+dkcolor(color)+"'")
	}
	if len(attrs) == 0 {
		svg.write("%v", escapeString(span.Text))
		return
	}

	// alignment-baseline is not inherited, so it is the text's again
	svg.write("<tspan alignment-baseline='middle' %v>%v</tspan>", strings.Join(attrs, " "), escapeString(span.Text))
}

// boxAttrs returns the x, y, width and height attributes of the box of
// radius around center
func boxAttrs(center, radius layout.Vector) string {
	return fmt.Sprintf("x='%v' y='%v' width='%v' height='%v'", center.X-radius.X, center.Y-radius.Y, 2*radius.X, 2*radius.Y)
}

// writeLabel writes plain text centered at center, or an HTML-like label
// as a foreignObject filling the box of the given half size.
func (svg *writer) writeLabel(graph *layout.Graph, label string, center, radius layout.Vector, fontSize layout.Length, fontName string, color layout.Color) {
	if !draw.IsHTMLLabel(label) {
		svg.writeText(graph, label, center, radius.X, fontSize, fontName, color)
		return
	}
	svg.write("<foreignObject %s", boxAttrs(center, radius))
	if fontSize != 0 {
		svg.write(" font-size='%v'", fontSize)
	}
	if fontName != "" {
		svg.write(" font-family='%v'", escapeString(fontName))
	}
	svg.write(" color='%v'", dkcolor(color))
	svg.write(`><body xmlns="http://www.w3.org/1999/xhtml" style="margin:0;display:flex;align-items:center;justify-content:center;height:100%%">%v</body>`, sanitizeHTML(label[1:len(label)-1]))
	svg.write("</foreignObject>")
}

// junctionRadius is the radius of the dot where the tree of a net branches
const junctionRadius = 2.5 * layout.Point

// Write renders the laid out graph as an SVG document.
//
// Nodes are drawn according to their shape and colors, edges as rounded
// polylines along their path with an arrowhead on directed edges, with a
// dot where the tree of a net branches. Labels wrapped in <...> are
// emitted as inline HTML.
func Write(w io.Writer, l *layout.Layout) error {
	svg := &writer{}
	svg.w = w
	graph := l.Graph

	topLeft, bottomRight := l.Extent()
	bottomRight = bottomRight.Add(l.Margin())
	svg.start(topLeft.X, topLeft.Y, bottomRight.X, bottomRight.Y)
	svg.writeStyle()
	svg.writeDefs()
	if graph.Background != nil {
		size := bottomRight.Sub(topLeft)
		svg.write("<rect x='%v' y='%v' width='%v' height='%v' fill='%v'/>", topLeft.X, topLeft.Y, size.X, size.Y, colortext(graph.Background))
	}

	svg.startG()
	svg.writeClusters(l)
	svg.writeWires(l)

	for i, edge := range graph.Edges {
		if edge.Invisible {
			continue
		}
		path := l.Edges[i]
		if len(path.Path) == 0 {
			// TODO: log invalid path
			continue
		}
		if !asWire(edge) {
			svg.writeEdge(graph, edge, path)
		}
		svg.writeEdgeLabels(graph, edge, path)
	}

	// the dots where the trees of nets branch, see layout.Edge.Net
	for _, p := range l.Junctions {
		svg.write("<circle class='junction' cx='%v' cy='%v' r='%v' fill='black'/>", p.X, p.Y, junctionRadius)
	}

	for i, node := range graph.Nodes {
		if !node.Invisible {
			svg.writeNode(graph, node, l.Nodes[i])
		}
	}

	svg.finishG()
	svg.finish()

	return svg.err
}

// writeClusters draws the frames of the visible clusters with their labels
func (svg *writer) writeClusters(l *layout.Layout) {
	graph := l.Graph
	for i, cluster := range graph.Clusters {
		if cluster.Invisible {
			continue
		}
		box := l.Clusters[i]
		radius := box.Size().Scale(0.5)
		svg.write("<rect class='cluster' %s", boxAttrs(box.TopLeft.Add(radius), radius))
		svg.write(" fill='%v'", ltcolor(cluster.FillColor))
		svg.write(" stroke='%v'", dkcolor(cluster.LineColor))
		svg.write("></rect>")
		if cluster.Label != "" {
			center := layout.Vector{X: (box.TopLeft.X + box.BottomRight.X) / 2, Y: box.TopLeft.Y + graph.LineHeight/2}
			svg.writeLabel(graph, cluster.Label, center, layout.Vector{X: radius.X, Y: graph.LineHeight / 2}, graph.FontSize, "", nil)
		}
	}
}

// asWire reports whether edge draws as the wire of its net, as the edges
// of nets without markers do
func asWire(edge *layout.Edge) bool {
	return edge.Net != "" && !edge.Invisible && !edge.HeadMarker().Drawn() && !edge.ArrowTail.Drawn()
}

// writeWires draws the wires of nets, each line once, in the style of the
// first edge of the net that draws as its wire
func (svg *writer) writeWires(l *layout.Layout) {
	graph := l.Graph
	for _, w := range l.Wires {
		i := slices.IndexFunc(graph.Edges, func(edge *layout.Edge) bool { return edge.Net == w.Net && asWire(edge) })
		if i < 0 {
			continue
		}
		edge := graph.Edges[i]
		svg.write("<path class='edge wire' stroke='%v'", dkcolor(edge.LineColor))
		svg.writeStroke(edge.LineWidth, edge.LineStyle)
		var d strings.Builder
		for _, s := range w.Segments {
			d.WriteString("M" + vec(s[0].X, s[0].Y) + "L" + vec(s[1].X, s[1].Y))
		}
		svg.write(" d='%v'><title>%v</title></path>", d.String(), escapeString(w.Net))
	}
}

// writeEdgeLabels draws the labels of an edge
// writeEdge writes the line of an edge drawn on its own, not as a wire
func (svg *writer) writeEdge(graph *layout.Graph, edge *layout.Edge, path layout.EdgePath) {
	svg.write("<path class='edge'")
	if marker := markerID(edge.HeadMarker()); marker != "" {
		svg.write(" marker-end='url(#%v)'", marker)
	}
	if marker := markerID(edge.ArrowTail); marker != "" {
		svg.write(" marker-start='url(#%v)'", marker)
	}

	svg.write(" stroke='%v'", dkcolor(edge.LineColor))
	svg.writeStroke(edge.LineWidth, edge.LineStyle)
	radius := graph.CornerRadius()
	if graph.Splines == layout.SplinesPolyline || graph.Splines == layout.SplinesOrtho {
		radius = 0
	}
	svg.write(" d='%v'>", roundedPath(path.Path, radius, graph.EdgePadding))

	if edge.Tooltip != "" {
		svg.write("<title>%v</title>", escapeString(edge.Tooltip))
	}
	svg.write("</path>")
}

func (svg *writer) writeEdgeLabels(graph *layout.Graph, edge *layout.Edge, path layout.EdgePath) {
	for _, label := range path.Labels(edge) {
		if label.Text != "" {
			svg.writeLabel(graph, label.Text, label.Center, label.Size.Scale(0.5), path.FontSize, edge.FontName, edge.FontColor)
		}
	}
}

// writeNode draws a node: its shape, extra peripheries, image and label
func (svg *writer) writeNode(graph *layout.Graph, node *layout.Node, box layout.NodeBox) {
	radius := box.Size.Scale(0.5)
	svgtag := svg.writeShape(box, radius)
	svg.write(" class='node'")

	fill := ltcolor(node.FillColor)
	if box.Shape == layout.PointShape && node.FillColor == nil {
		fill = dkcolor(node.LineColor) // points are solid
	}
	svg.write(" fill='%v'", fill)
	svg.write(" stroke='%v'", dkcolor(node.LineColor))
	svg.writeStroke(node.LineWidth, node.LineStyle)

	svg.write(">")
	if node.Tooltip != "" {
		svg.write("<title>%v</title>", escapeString(node.Tooltip))
	}
	svg.write("</%v>", svgtag)

	// extra peripheries are inset outlines without fill
	for i := 1; i < node.Peripheries; i++ {
		inset := layout.Length(i) * peripheryGap
		svg.writeShape(box, radius.Add(layout.Vector{X: -inset, Y: -inset}))
		svg.write(" fill='none'")
		svg.write(" stroke='%v'", dkcolor(node.LineColor))
		svg.writeStroke(node.LineWidth, node.LineStyle)
		svg.write("/>")
	}

	if node.Image != "" {
		svg.write("<image href='%v' %s preserveAspectRatio='xMidYMid meet'/>", escapeString(node.Image), boxAttrs(box.Center, radius))
	}

	if box.Shape == layout.Record {
		svg.writeRecord(graph, node, box, layoutRecord(graph, node, box), box.TopLeft())
		return
	}
	if box.Label != "" {
		svg.writeLabel(graph, box.Label, box.Center, radius, box.FontSize, node.FontName, node.FontColor)
	}
}

// peripheryGap matches layout.peripheryGap
const peripheryGap = 4 * layout.Point

// writeShape opens the node's shape element with the given half size and
// returns the tag name; attributes can follow.
func (svg *writer) writeShape(box layout.NodeBox, radius layout.Vector) string {
	c := box.Center
	switch box.Shape {
	case layout.Auto:
		r := min(radius.X, radius.Y) / 4
		svg.write("<rect %s rx='%v'", boxAttrs(c, radius), r)
		return "rect"
	case layout.Ellipse:
		svg.write("<ellipse cx='%v' cy='%v' rx='%v' ry='%v'", c.X, c.Y, radius.X, radius.Y)
		return "ellipse"
	case layout.Box, layout.Record:
		svg.write("<rect %s", boxAttrs(c, radius))
		return "rect"
	case layout.Square:
		r := max(radius.X, radius.Y)
		svg.write("<rect %s", boxAttrs(c, layout.Vector{X: r, Y: r}))
		return "rect"
	case layout.None:
		svg.write("<g %s", boxAttrs(c, radius))
		return "g"
	case layout.Diamond, layout.Octagon:
		svg.write("<polygon points='")
		for i, p := range box.Outline(box.Size.X/2 - radius.X) {
			if i > 0 {
				svg.write(" ")
			}
			svg.write("%v,%v", p.X, p.Y)
		}

		svg.write("'")
		return "polygon"
	default:
		r := max(radius.X, radius.Y)
		svg.write("<circle cx='%v' cy='%v' r='%v'", c.X, c.Y, r)
		return "circle"
	}
}

// writeStroke writes stroke width and dash attributes for a line style
func (svg *writer) writeStroke(width layout.Length, style layout.LineStyle) {
	switch style {
	case layout.Bold:
		width *= 2
	case layout.Dashed:
		svg.write(" stroke-dasharray='%v'", 5*width)
	case layout.Dotted:
		svg.write(" stroke-dasharray='%v %v' stroke-linecap='round'", width, 2*width)
	}

	svg.write(" stroke-width='%v'", width)
}

// sanitizeHTML normalizes an HTML-like label into well-formed XHTML and
// strips anything that could run script: script-like elements, on*
// handlers and javascript urls.
func sanitizeHTML(s string) string {
	root := &html.Node{Type: html.ElementNode}
	nodes, err := html.ParseFragment(strings.NewReader(s), root)
	if err != nil {
		return escapeString(s)
	}

	for _, node := range nodes {
		root.AppendChild(node)
	}
	sanitizeNode(root)
	var out strings.Builder
	for node := root.FirstChild; node != nil; node = node.NextSibling {
		renderXML(&out, node)
	}
	return out.String()
}

// renderXML writes n as XML. Comments and other non-element nodes are
// dropped, and so are attributes whose name is not an XML name without a
// namespace prefix; elements with such names are replaced by their
// content.
func renderXML(out *strings.Builder, n *html.Node) {
	switch n.Type {
	case html.TextNode:
		out.WriteString(escapeString(n.Data))
		return
	case html.ElementNode:
	default:
		return
	}

	named := xmlName(n.Data)
	if named {
		out.WriteString("<" + n.Data)
		seen := map[string]bool{}
		for _, a := range n.Attr {
			if a.Namespace == "" && xmlName(a.Key) && !seen[a.Key] {
				seen[a.Key] = true
				out.WriteString(" " + a.Key + `="` + escapeString(a.Val) + `"`)
			}
		}

		if n.FirstChild == nil {
			out.WriteString("/>")
			return
		}
		out.WriteString(">")
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		renderXML(out, c)
	}
	if named {
		out.WriteString("</" + n.Data + ">")
	}
}

// xmlName reports whether s is an XML name without a namespace prefix
func xmlName(s string) bool {
	for i, r := range s {
		if !(unicode.IsLetter(r) || r == '_' || i > 0 && (unicode.IsDigit(r) || r == '-' || r == '.')) {
			return false
		}
	}
	return s != ""
}

func sanitizeNode(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode {
			switch c.Data {
			case "script", "style", "iframe", "object", "embed", "link", "meta", "base", "form", "svg", "math",
				// raw text elements are rendered unescaped, so their text would
				// become markup when the SVG is read as XML
				"noscript", "xmp", "noembed", "noframes", "plaintext":
				n.RemoveChild(c)
				c = next
				continue
			}
		}
		sanitizeNode(c)
		c = next
	}

	if n.Type != html.ElementNode {
		return
	}
	n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool {
		key := strings.ToLower(a.Key)
		// URL parsing strips ASCII tabs and newlines anywhere in a URL,
		// and leading/trailing C0 controls and spaces before reading its scheme.
		val := strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(a.Val)
		val = strings.ToLower(strings.TrimFunc(val, func(r rune) bool { return r <= 0x20 }))
		return strings.HasPrefix(key, "on") ||
			((key == "href" || key == "src" || key == "xlink:href" || key == "action" || key == "formaction") &&
				(strings.HasPrefix(val, "javascript:") || strings.HasPrefix(val, "data:")))
	})
}

// escapeString escapes s for XML text and attribute values, dropping
// characters that XML 1.0 does not allow
func escapeString(s string) string {
	return stdhtml.EscapeString(strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' || 0x20 <= r && r <= 0xD7FF || 0xE000 <= r && r <= 0xFFFD || 0x10000 <= r {
			return r
		}
		return -1
	}, s))
}
