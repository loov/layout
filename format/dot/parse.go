// Package dot parses the Graphviz dot file format into layout graphs and
// writes laid out graphs back as dot.
//
// The parser reads these attributes; everything else is ignored without
// an error. The parser clamps minlen to layout.MaxMinLen.
//
//   - graph: rankdir, splines (polyline, line, ortho), nodesep, ranksep,
//     bb
//   - subgraph: rank (same, min, source, max, sink); for cluster
//     subgraphs also label, color, pencolor, fillcolor, bgcolor and
//     style (filled, invis)
//   - node: label, shape, style, color, pencolor, fillcolor, fontcolor,
//     fontname, fontsize, penwidth, width, height, fixedsize,
//     peripheries, image, tooltip, pos, and turns, which is not
//     Graphviz's: the ways layout may turn the node, see
//     layout.Node.Turns, as "90", "180", "mirror" or "all", or several
//     of them apart by commas, and ports, which is not Graphviz's
//     either: ports at exact spots on the outline of the node, see
//     layout.Port, apart by commas, each name:side:offset with the side
//     w, e, n or s and the offset in points, and :stub=length after it
//     for a stub, such as ports="in:w:12, out:e:30, vcc:n:20:stub=10";
//     edges end at them by name, as at the fields of a record
//   - edge: label, style, color, pencolor, fontcolor, fontname, fontsize,
//     penwidth, weight, minlen, dir, arrowhead, arrowtail, headport,
//     tailport, tooltip, pos, lp, and net, which is not Graphviz's: the
//     net of a schematic the edge is part of, see layout.Edge.Net
//
// Write uses layoutports, layoutheadport and layouttailport for custom
// ports that Graphviz would reject. These attributes use the same syntax
// with URL query escaping for names containing commas, colons or spaces.
//
// When every node has a pos, the positions go into layout.Node.Pos and
// layout keeps them, like dot -n. It reads turned as the orientation
// of the pinned node and head_lp and tail_lp as end label positions.
//
// Known gaps:
//
//   - Shapes other than box, rect, rectangle, square, circle,
//     doublecircle, ellipse, oval, none, plaintext, plain, point, record,
//     Mrecord, diamond, octagon, doubleoctagon and tripleoctagon draw as
//     boxes; that includes polygon.
//     Mrecord draws with square corners.
//   - Arrowheads other than normal, vee, dot, odot and none draw as a
//     normal arrowhead.
//   - Colors are names from the X11 scheme or #RRGGBB and #RRGGBBAA;
//     HSV values, color lists and gradients are ignored.
//   - Styles other than solid, dashed, dotted, bold, filled and invis
//     are ignored; rounded and diagonals have no effect.
//   - A port names a field of a record, see layout.Edge.FromField, or of
//     an HTML-like table with borders, or a compass point. The compass
//     point of a field, as in "node:f0:w", pins the end to that side of
//     the node, level with the field, rather than to the field's corner.
//   - minlen=0 is ignored; put such nodes in a rank=same subgraph.
//   - The graph label, labels on subgraphs that are not clusters and
//     xlabel are not drawn. headlabel and taillabel go beside the ends
//     of their edges, see layout.Edge.HeadLabel, in the edge's font;
//     labelangle, labeldistance, labelfloat and the labelfont attributes
//     are ignored.
//   - concentrate shares the starts of ortho edges, see
//     layout.Graph.MergeEdges; edges into a node stay apart.
//   - Layout controls such as constraint, group, ordering, compound with
//     lhead and ltail, newrank, size, ratio and rotate have no effect.
package dot

import (
	"errors"
	"io"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/loov/layout"
	"github.com/loov/layout/internal/draw"

	"gonum.org/v1/gonum/graph/formats/dot"
	"gonum.org/v1/gonum/graph/formats/dot/ast"
)

// Parse reads dot from r and returns every graph it contains.
func Parse(r io.Reader) ([]*layout.Graph, error) { return parse(dot.Parse(r)) }

// ParseFile reads dot from the file at path and returns every graph it contains.
func ParseFile(path string) ([]*layout.Graph, error) { return parse(dot.ParseFile(path)) }

// ParseString parses dot from s and returns every graph it contains.
func ParseString(s string) ([]*layout.Graph, error) { return parse(dot.ParseString(s)) }

// parseError is panicked by the parser on input it cannot represent and
// returned by parse
type parseError struct{ error }

// parse converts a parsed dot file into layout graphs
func parse(file *ast.File, err error) (_ []*layout.Graph, failed error) {
	if err != nil {
		return nil, err
	}
	defer func() {
		if r := recover(); r != nil {
			perr, ok := r.(parseError)
			if !ok {
				panic(r)
			}
			failed = perr.error
		}
	}()

	graphs := []*layout.Graph{}
	for _, graphStmt := range file.Graphs {
		graphStmt.ID = unquote(graphStmt.ID)
		literal := map[string]bool{}
		unquoteStmts(graphStmt.Stmts, literal)
		parser := &parserContext{positioned: map[*layout.Node]bool{}, outlines: map[*layout.Node]*outlines{}, literal: literal}
		parser.Graph = layout.NewGraph()
		if graphStmt.Strict {
			parser.strict = map[[2]*layout.Node]*strictEdge{}
		}
		parser.parse(graphStmt)
		graphs = append(graphs, parser.Graph)
	}

	return graphs, nil
}

// unquoteStmts strips dot quotes from every identifier and attribute
// value, so "a" and a name the same node and shape="box" reads as box.
// Labels keep their quotes and escapes for expandLabel. Quoted node ids
// that read as HTML, such as "<init>", go into literal, so that their
// default label stays text.
func unquoteStmts(stmts []ast.Stmt, literal map[string]bool) {
	for _, stmt := range stmts {
		switch stmt := stmt.(type) {
		case *ast.NodeStmt:
			stmt.Node.ID = unquoteID(stmt.Node.ID, literal)
			unquoteAttrs(stmt.Attrs)
		case *ast.EdgeStmt:
			unquoteVertex(stmt.From, literal)
			for to := stmt.To; to != nil; to = to.To {
				unquoteVertex(to.Vertex, literal)
			}
			unquoteAttrs(stmt.Attrs)
		case *ast.AttrStmt:
			unquoteAttrs(stmt.Attrs)
		case *ast.Attr:
			unquoteAttrs([]*ast.Attr{stmt})
		case *ast.Subgraph:
			stmt.ID = unquote(stmt.ID)
			unquoteStmts(stmt.Stmts, literal)
		}
	}
}

// unquoteID unquotes a node id, noting quoted ids that read as HTML
func unquoteID(id string, literal map[string]bool) string {
	unquoted := unquote(id)
	if unquoted != id && draw.IsHTMLLabel(unquoted) {
		literal[unquoted] = true
	}
	return unquoted
}

func unquoteVertex(v ast.Vertex, literal map[string]bool) {
	switch v := v.(type) {
	case *ast.Node:
		v.ID = unquoteID(v.ID, literal)
	case *ast.Subgraph:
		v.ID = unquote(v.ID)
		unquoteStmts(v.Stmts, literal)
	}
}

func unquoteAttrs(attrs []*ast.Attr) {
	for _, attr := range attrs {
		if attr.Key != "label" && attr.Key != "headlabel" && attr.Key != "taillabel" {
			attr.Val = unquote(attr.Val)
		}
	}
}

// unquote strips the quotes of a dot string and undoes the escapes that
// quote in write.go adds.
func unquote(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return unescape.Replace(s[1 : len(s)-1])
	}
	return s
}

var unescape = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\n`, "\n")

// expandLabel interprets a label value. In quoted strings \n, \l and \r
// break lines, \l and \r with the mark of where the line goes, see
// draw.Lines, and names replace their escapes, given as pairs such as
// `\N`, node.ID; other escapes are kept for record labels. A final line
// break only ends the last line, as in Graphviz. A quoted label that
// reads as HTML, such as "<init>", gets the literalMark prefix. HTML
// labels and plain ids are returned as they are.
func expandLabel(raw string, names ...string) string {
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return raw
	}
	escapes := append([]string{`\\`, `\`, `\"`, `"`, `\n`, "\n", `\l`, draw.LeftMark + "\n", `\r`, draw.RightMark + "\n"}, names...)
	label := strings.TrimSuffix(strings.NewReplacer(escapes...).Replace(raw[1:len(raw)-1]), "\n")
	if draw.IsHTMLLabel(label) {
		label = literalMark + label
	}
	return label
}

// A name without a compass suffix may itself name a compass point.
// Resolve it after the node declaration, which can follow the edge.
type portIndex map[*layout.Node]map[string]bool

func (index portIndex) resolve(node *layout.Node, field string, compass layout.Compass) (string, layout.Compass) {
	if field == "" {
		return "", compass
	}
	fields, ok := index[node]
	if !ok {
		fields = make(map[string]bool)
		var names []string
		if node.Shape == layout.Record {
			names = draw.ParseRecord(node.DefaultLabel(), false).PortNames()
		} else if draw.IsHTMLLabel(node.DefaultLabel()) {
			names = draw.TablePorts(node.DefaultLabel())
		}
		for _, name := range names {
			fields[name] = false
		}
		for _, p := range node.Ports {
			fields[p.Name] = true
		}
		index[node] = fields
	}
	if fixed, found := fields[field]; found {
		if fixed {
			compass = layout.CompassAuto
		}
		return field, compass
	}
	if compass == layout.CompassAuto {
		compass = parseCompass(field)
	}
	return "", compass
}

// literalMark is a zero width space that keeps quoted text in angle
// brackets from being drawn as an HTML label. It is not visible and
// takes no room.
const literalMark = "\u200b"

// parserContext holds the attribute defaults in effect for a (sub)graph
type parserContext struct {
	Graph   *layout.Graph
	Cluster string

	allAttrs  []*ast.Attr
	nodeAttrs []*ast.Attr
	edgeAttrs []*ast.Attr

	touched []*layout.Node // nodes referenced in this (sub)graph

	positioned map[*layout.Node]bool // nodes with a pos attribute
	literal    map[string]bool       // quoted node ids that read as HTML
	outlines   map[*layout.Node]*outlines

	// strict holds the edges of a strict graph by their ends; nil when
	// the graph allows multi-edges
	strict map[[2]*layout.Node]*strictEdge
}

// strictEdge is an edge of a strict graph with every attribute assigned
// to it so far, as later statements for the same ends merge into it
type strictEdge struct {
	edge  *layout.Edge
	attrs []*ast.Attr
}

// outlines is what decides a node's peripheries, and whether its shape
// overrides its size, over all of its attribute assignments: Graphviz
// draws doublecircle and doubleoctagon with two, and tripleoctagon with
// three, unless peripheries is set
type outlines struct {
	// Keep inherited fill state separate from the computed fill color.
	filled      bool
	color, fill layout.Color
	shape       int  // the outlines of the shape, 0 for one
	set         bool // peripheries was set explicitly
	// the shape is plain: plaintext with width and height 0, whatever
	// they are set to, so that the node is as small as its label
	plain bool
	// the shape is a point, which Graphviz draws as wide as tall: as the
	// smaller of width and height when both are set, so that height=0
	// makes the smallest point whatever width the defaults give
	point, width, height bool
}

func (context *parserContext) parse(src *ast.Graph) {
	context.Graph.ID = src.ID
	context.Graph.Directed = src.Directed
	context.parseStmts(src.Stmts)
	for _, node := range context.Graph.Nodes {
		// record labels are never HTML, and their <port> must lead; an
		// HTML-like one has HTML text in its fields
		if node.Shape == layout.Record {
			if draw.IsHTMLLabel(node.Label) {
				node.Label = draw.PlainLabel(node.Label)
			}
			node.Label = strings.TrimPrefix(node.Label, literalMark)
		}
	}

	ports := portIndex{}
	for _, edge := range context.Graph.Edges {
		edge.FromField, edge.FromPort = ports.resolve(edge.From, edge.FromField, edge.FromPort)
		edge.ToField, edge.ToPort = ports.resolve(edge.To, edge.ToField, edge.ToPort)
	}
	applyGraphAttrs(context.Graph, context.allAttrs)
	context.pin()
}

// pin flips the y axis of the positions from dot's upwards to ours when
// every node has a pos; layout then keeps them.
func (context *parserContext) pin() {
	graph := context.Graph
	if len(graph.Nodes) == 0 {
		return
	}
	mirror := layout.Length(math.Inf(-1))
	for _, node := range graph.Nodes {
		if !context.positioned[node] {
			return
		}
		mirror = max(mirror, node.Pos.Y+node.MinSize.Y/2)
	}

	// the bounding box, when present, gives the exact extent; mirroring
	// within it keeps coordinates in place
	for _, attr := range context.allAttrs {
		if attr.Key == "bb" {
			if corners := strings.Split(attr.Val, ","); len(corners) == 4 {
				lly, okl := parseFloat(corners[1], layout.Point)
				ury, oku := parseFloat(corners[3], layout.Point)
				if okl && oku {
					mirror = layout.Length(lly + ury)
				}
			}
		}
	}

	flip := func(v *layout.Vector) { v.Y = mirror - v.Y }
	for _, node := range graph.Nodes {
		flip(node.Pos)
	}
	for _, edge := range graph.Edges {
		for i := range edge.Pos {
			flip(&edge.Pos[i])
		}
		for _, p := range []*layout.Vector{edge.LabelPos, edge.HeadLabelPos, edge.TailLabelPos} {
			if p != nil {
				flip(p)
			}
		}
	}
}

// notePos remembers nodes that got a valid pos attribute
func (context *parserContext) notePos(node *layout.Node, attrs []*ast.Attr) {
	for _, attr := range attrs {
		if _, ok := parsePoint(attr.Val); ok && attr.Key == "pos" {
			context.positioned[node] = true
		}
	}
}

// parsePoint reads "x,y" in points, ignoring a trailing "!"
func parsePoint(s string) (layout.Vector, bool) {
	x, y, ok := strings.Cut(strings.TrimSuffix(s, "!"), ",")
	if !ok {
		return layout.Vector{}, false
	}
	fx, okx := parseFloat(x, layout.Point)
	fy, oky := parseFloat(y, layout.Point)
	return layout.Vector{X: layout.Length(fx), Y: layout.Length(fy)}, okx && oky
}

// parseSpline reads an edge pos: points separated by spaces, where "s,x,y"
// and "e,x,y" are the arrow tips at the start and end
func parseSpline(s string) []layout.Vector {
	var start, end *layout.Vector
	var points []layout.Vector
	for field := range strings.FieldsSeq(s) {
		prefix := ""
		if len(field) > 2 && field[1] == ',' && (field[0] == 's' || field[0] == 'e') {
			prefix, field = field[:1], field[2:]
		}
		p, ok := parsePoint(field)
		if !ok {
			continue
		}
		switch prefix {
		case "s":
			start = &p
		case "e":
			end = &p
		default:
			points = append(points, p)
		}
	}

	// Repeated controls encode straight segments in our DOT output.
	points = slices.Compact(points)

	// The spline stops at the arrow base; replace the base with the tip,
	// which lies on the line continuing the spline.
	if start != nil {
		if len(points) > 1 {
			points = points[1:]
		}
		points = append([]layout.Vector{*start}, points...)
	}
	if end != nil {
		if len(points) > 1 {
			points = points[:len(points)-1]
		}
		points = append(points, *end)
	}
	return slices.Compact(points)
}

// applyGraphAttrs applies graph level attributes
func applyGraphAttrs(graph *layout.Graph, attrs []*ast.Attr) {
	for _, attr := range attrs {
		switch attr.Key {
		case "rankdir":
			switch strings.ToUpper(attr.Val) {
			case "LR":
				graph.RankDir = layout.LeftToRight
			case "RL":
				graph.RankDir = layout.RightToLeft
			case "BT":
				graph.RankDir = layout.BottomToTop
			default:
				graph.RankDir = layout.TopToBottom
			}
		case "splines":
			switch strings.ToLower(attr.Val) {
			case "polyline":
				graph.Splines = layout.SplinesPolyline
			case "line", "false":
				graph.Splines = layout.SplinesLine
			case "ortho":
				graph.Splines = layout.SplinesOrtho
			}
		case "concentrate":
			graph.MergeEdges, _ = strconv.ParseBool(attr.Val)
		case "bgcolor":
			setColor(&graph.Background, attr.Val)
		case "nodesep":
			setLength(&graph.NodePadding, attr.Val, layout.Inch)
		case "ranksep":
			setLength(&graph.RowPadding, attr.Val, layout.Inch)
		}
	}
}

func (context *parserContext) parseStmts(stmts []ast.Stmt) {
	for _, stmt := range stmts {
		switch stmt := stmt.(type) {
		case *ast.NodeStmt:
			context.parseNode(stmt)
		case *ast.EdgeStmt:
			context.parseEdge(stmt)
		case *ast.AttrStmt:
			switch stmt.Kind {
			case ast.NodeKind:
				context.nodeAttrs = append(context.nodeAttrs, stmt.Attrs...)
			case ast.EdgeKind:
				context.edgeAttrs = append(context.edgeAttrs, stmt.Attrs...)
			case ast.GraphKind:
				context.allAttrs = append(context.allAttrs, stmt.Attrs...)
			default:
				panic("unknown attr target kind")
			}
		case *ast.Attr:
			context.allAttrs = append(context.allAttrs, stmt)
		case *ast.Subgraph:
			context.parseSubgraph(stmt)
		}
	}
}

// parseSubgraph parses a subgraph in a context that inherits the current
// attribute defaults, recording clusters and rank constraints. Its nodes
// count as touched in this context too.
func (context *parserContext) parseSubgraph(src *ast.Subgraph) *parserContext {
	start := len(context.Graph.Clusters)
	subcontext := &parserContext{positioned: context.positioned, outlines: context.outlines, strict: context.strict, literal: context.literal}
	subcontext.Graph = context.Graph
	subcontext.allAttrs = append(subcontext.allAttrs, context.allAttrs...)
	subcontext.nodeAttrs = append(subcontext.nodeAttrs, context.nodeAttrs...)
	subcontext.edgeAttrs = append(subcontext.edgeAttrs, context.edgeAttrs...)
	subcontext.parseStmts(src.Stmts)
	for _, node := range subcontext.touched {
		if !slices.Contains(context.touched, node) {
			context.touched = append(context.touched, node)
		}
	}
	if strings.HasPrefix(src.ID, "cluster") && len(subcontext.touched) > 0 {
		cluster := &layout.Cluster{ID: src.ID, Nodes: subcontext.touched}
		// outer before inner, so inner clusters are drawn on top
		for _, inner := range context.Graph.Clusters[start:] {
			if inner.Parent == nil {
				inner.Parent = cluster
			}
		}
		context.Graph.Clusters = slices.Insert(context.Graph.Clusters, start, cluster)
		var color layout.Color
		filled := false
		for _, attr := range subgraphAttrs(src.Stmts) {
			switch attr.Key {
			case "label":
				cluster.Label = expandLabel(attr.Val, `\G`, src.ID)
			case "color":
				setColor(&color, attr.Val)
				setColor(&cluster.LineColor, attr.Val)
			case "pencolor":
				setColor(&cluster.LineColor, attr.Val)
			case "fillcolor", "bgcolor":
				setColor(&cluster.FillColor, attr.Val)
			case "style":
				filled = strings.Contains(attr.Val, "filled")
				cluster.Invisible = hasStyle(attr.Val, "invis")
			}
		}

		if filled && cluster.FillColor == nil {
			cluster.FillColor = color
		}
	}

	// rank set on an enclosing graph before this subgraph is inherited
	switch lastAttr(subcontext.allAttrs, "rank") {
	case "same":
		if len(subcontext.touched) > 1 {
			context.Graph.SameRank = append(context.Graph.SameRank, subcontext.touched)
		}
	case "min", "source":
		context.Graph.MinRank = appendMissing(context.Graph.MinRank, subcontext.touched)
	case "max", "sink":
		context.Graph.MaxRank = appendMissing(context.Graph.MaxRank, subcontext.touched)
	}

	return subcontext
}

func (context *parserContext) ensureNode(id string) *layout.Node {
	if id == "" {
		panic(parseError{errors.New("dot: empty node id")})
	}
	node, exists := context.Graph.NodeByID[id]
	if !exists {
		node = context.Graph.Node(id)
		node.Label = node.ID // dot's default label is the id, label="" is empty
		if context.literal[id] {
			node.Label = literalMark + id
		}
		context.outlines[node] = &outlines{}
		applyNodeAttrs(context.Graph.ID, node, context.nodeAttrs, context.outlines[node])
		context.notePos(node, context.nodeAttrs)
	}
	if !slices.Contains(context.touched, node) {
		context.touched = append(context.touched, node)
	}
	return node
}

// subgraphAttrs returns the attributes set directly on a subgraph
func subgraphAttrs(stmts []ast.Stmt) []*ast.Attr {
	var attrs []*ast.Attr
	for _, stmt := range stmts {
		switch stmt := stmt.(type) {
		case *ast.Attr:
			attrs = append(attrs, stmt)
		case *ast.AttrStmt:
			if stmt.Kind == ast.GraphKind {
				attrs = append(attrs, stmt.Attrs...)
			}
		}
	}

	return attrs
}

// appendMissing appends the nodes that are not yet in list, so that nested
// subgraphs inheriting a rank do not repeat their nodes.
func appendMissing(list, nodes []*layout.Node) []*layout.Node {
	for _, node := range nodes {
		if !slices.Contains(list, node) {
			list = append(list, node)
		}
	}
	return list
}

// lastAttr returns the value of the last assignment to key, since later
// assignments override earlier ones in Graphviz.
func lastAttr(attrs []*ast.Attr, key string) string {
	val := ""
	for _, attr := range attrs {
		if attr.Key == key {
			val = attr.Val
		}
	}
	return val
}

func (context *parserContext) parseNode(src *ast.NodeStmt) {
	node := context.ensureNode(src.Node.ID)
	applyNodeAttrs(context.Graph.ID, node, src.Attrs, context.outlines[node])
	context.notePos(node, src.Attrs)
}

func (context *parserContext) parseEdge(edgeStmt *ast.EdgeStmt) {
	sources := context.ensureVertex(edgeStmt.From)
	sourcePort := vertexPort(edgeStmt.From)
	to := edgeStmt.To
	for to != nil {
		targets := context.ensureVertex(to.Vertex)
		targetPort := vertexPort(to.Vertex)
		// Endpoint ports override inherited defaults. Explicit attributes
		// on this statement take precedence over both.
		attrs := edgeStmt.Attrs
		if sourcePort != "" || targetPort != "" {
			var ports []*ast.Attr
			if sourcePort != "" {
				ports = append(ports, &ast.Attr{Key: "layouttailport", Val: sourcePort})
			}
			if targetPort != "" {
				ports = append(ports, &ast.Attr{Key: "layoutheadport", Val: targetPort})
			}
			attrs = append(ports, attrs...)
		}
		for _, source := range sources {
			for _, target := range targets {
				if context.mergeStrict(source, target, attrs) {
					continue
				}
				edge := layout.NewEdge(source, target)

				edge.Directed = to.Directed
				attrs := slices.Concat(context.edgeAttrs, attrs)
				applyEdgeAttrs(context.Graph.ID, edge, attrs)
				if context.strict != nil {
					context.strict[[2]*layout.Node{source, target}] = &strictEdge{edge, attrs}
				}

				context.Graph.Edges = append(context.Graph.Edges, edge)
			}
		}

		sources = targets
		sourcePort = targetPort
		to = to.To
	}
}

// mergeStrict merges an edge statement between source and target into
// the existing edge between them in a strict graph, in either direction
// when undirected. It reports whether there was one. As in Graphviz, the
// statement's attributes apply but defaults set since do not.
func (context *parserContext) mergeStrict(source, target *layout.Node, attrs []*ast.Attr) bool {
	prev, ok := context.strict[[2]*layout.Node{source, target}]
	if !ok && !context.Graph.Directed {
		prev, ok = context.strict[[2]*layout.Node{target, source}]
		if ok {
			attrs = slices.Clone(attrs)
			for i, attr := range attrs {
				key, custom := strings.CutPrefix(attr.Key, "layout")
				switch key {
				case "headport", "tailport":
					if key == "headport" {
						key = "tailport"
					} else {
						key = "headport"
					}
					if custom {
						key = "layout" + key
					}
					attrs[i] = &ast.Attr{Key: key, Val: attr.Val}
				}
			}
		}
	}
	if !ok {
		return false
	}
	prev.attrs = append(prev.attrs, attrs...)
	applyEdgeAttrs(context.Graph.ID, prev.edge, prev.attrs)
	return true
}

// vertexPort returns the field and the compass point of the port of a
// node vertex, see parsePort
func vertexPort(v ast.Vertex) string {
	node, ok := v.(*ast.Node)
	if !ok || node.Port == nil {
		return ""
	}
	port := url.QueryEscape(unquote(node.Port.ID))
	if node.Port.CompassPoint != ast.CompassPointNone {
		port += ":" + node.Port.CompassPoint.String()
	}
	return strings.TrimPrefix(port, ":")
}

// parseTurns reads the turns a node allows, see layout.Node.Turns, as a
// list of 90, 180 and mirror, or all of them, apart by commas or spaces;
// 270 is 90
func parseTurns(s string) layout.Turns {
	var turns layout.Turns
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		switch strings.ToLower(f) {
		case "90", "270":
			turns |= layout.TurnQuarter
		case "180":
			turns |= layout.TurnHalf
		case "mirror":
			turns |= layout.TurnMirror
		case "all", "true":
			turns |= layout.TurnQuarter | layout.TurnHalf | layout.TurnMirror
		}
	}
	return turns
}

// parsePorts reads the ports of a node, see layout.Port, apart by commas,
// each name:side:offset[:stub=length], lengths in points; malformed ones
// are left out
func parsePorts(s string, escaped bool) []layout.Port {
	var ports []layout.Port
	for item := range strings.SplitSeq(s, ",") {
		parts := strings.Split(strings.TrimSpace(item), ":")
		if len(parts) < 3 || parts[0] == "" {
			continue
		}
		p := layout.Port{Name: parts[0]}
		if escaped {
			name, err := url.QueryUnescape(p.Name)
			if err != nil {
				continue
			}
			p.Name = name
		}
		switch strings.ToLower(parts[1]) {
		case "w":
			p.Side = layout.West
		case "e":
			p.Side = layout.East
		case "n":
			p.Side = layout.North
		case "s":
			p.Side = layout.South
		default:
			continue
		}
		offset, ok := parseFloat(parts[2], layout.Point)
		if !ok {
			continue
		}
		p.Offset = layout.Length(offset)
		for _, opt := range parts[3:] {
			if v, found := strings.CutPrefix(opt, "stub="); found {
				setLength(&p.Stub, v, layout.Point)
			}
		}
		ports = append(ports, p)
	}
	return ports
}

// parsePort leaves a lone name for portIndex.resolve to disambiguate.
func parsePort(attr *ast.Attr) (string, layout.Compass) {
	name, side, _ := strings.Cut(attr.Val, ":")
	if strings.HasPrefix(attr.Key, "layout") {
		field, err := url.QueryUnescape(name)
		if err != nil {
			return "", layout.CompassAuto
		}
		name = field
	}
	return name, parseCompass(side)
}

// parseCompass reads a port such as "n" or "port:n" as its compass point.
// Named ports and "_" give CompassAuto.
func parseCompass(port string) layout.Compass {
	if i := strings.LastIndexByte(port, ':'); i >= 0 {
		port = port[i+1:]
	}
	switch c := layout.Compass(port); c {
	case layout.North, layout.NorthEast, layout.East, layout.SouthEast,
		layout.South, layout.SouthWest, layout.West, layout.NorthWest, layout.Center:
		return c
	}
	return layout.CompassAuto
}

func (context *parserContext) ensureVertex(src ast.Vertex) []*layout.Node {
	switch src := src.(type) {
	case *ast.Node:
		return []*layout.Node{context.ensureNode(src.ID)}
	case *ast.Subgraph:
		return context.parseSubgraph(src).touched
	default:
		return nil
	}
}

// applyNodeAttrs applies attrs to node of the graph named graphID;
// outlines carries what earlier assignments to the node set
func applyNodeAttrs(graphID string, node *layout.Node, attrs []*ast.Attr, outlines *outlines) {
	for _, attr := range attrs {
		switch attr.Key {
		case "style":
			outlines.filled = hasStyle(attr.Val, "filled")
			node.Invisible = hasStyle(attr.Val, "invis")
			setLineStyle(&node.LineStyle, attr.Val)
		case "fixedsize":
			node.FixedSize = attr.Val == "true" || attr.Val == "shape"
		case "turned":
			for o := layout.Upright; o <= layout.Mirrored|layout.Turned270; o++ {
				if o.String() == attr.Val {
					node.Orientation = o
					break
				}
			}
		case "turns":
			node.Turns = parseTurns(attr.Val)
		case "ports", "layoutports":
			node.Ports = parsePorts(attr.Val, attr.Key == "layoutports")
		case "peripheries":
			if n, err := strconv.Atoi(attr.Val); err == nil {
				node.Peripheries = n
				outlines.set = true
			}
		case "image":
			node.Image = attr.Val
		case "shape":
			setShape(&node.Shape, attr.Val)
			outlines.shape = map[string]int{"doublecircle": 2, "doubleoctagon": 2, "tripleoctagon": 3}[attr.Val]
			outlines.plain = attr.Val == "plain"
			outlines.point = attr.Val == "point"
		case "label":
			node.Label = expandLabel(attr.Val, `\N`, node.ID, `\G`, graphID)
			node.NoLabel = node.Label == ""
		case "color":
			setColor(&outlines.color, attr.Val)
			setColor(&node.LineColor, attr.Val)
		case "fontcolor":
			setColor(&node.FontColor, attr.Val)
		case "fontname":
			node.FontName = attr.Val
		case "fontsize":
			setLength(&node.FontSize, attr.Val, layout.Point)
		case "pencolor":
			setColor(&node.LineColor, attr.Val)
		case "penwidth":
			setLength(&node.LineWidth, attr.Val, layout.Point)
		case "fillcolor":
			setColor(&outlines.fill, attr.Val)
		case "width":
			setLength(&node.MinSize.X, attr.Val, layout.Inch)
			outlines.width = true
		case "height":
			setLength(&node.MinSize.Y, attr.Val, layout.Inch)
			outlines.height = true
		case "tooltip":
			node.Tooltip = attr.Val
		case "pos":
			if p, ok := parsePoint(attr.Val); ok {
				node.Pos = &p
			}
		}
	}

	// style=filled without fillcolor fills with the outline color
	node.FillColor = outlines.fill
	if outlines.filled && node.FillColor == nil {
		node.FillColor = outlines.color
	}

	// the shape's outlines unless set otherwise
	if !outlines.set {
		node.Peripheries = outlines.shape
	}
	if outlines.plain {
		node.MinSize = layout.Vector{}
	}
	if outlines.point && outlines.width && outlines.height {
		m := min(node.MinSize.X, node.MinSize.Y)
		node.MinSize = layout.Vector{X: m, Y: m}
	}
}

// applyEdgeAttrs applies all attributes of an edge of the graph named
// graphID, defaults first. Explicit arrowhead and arrowtail win over the
// arrows dir implies, wherever they appear.
func applyEdgeAttrs(graphID string, edge *layout.Edge, attrs []*ast.Attr) {
	var head, tail layout.Arrow
	for _, attr := range attrs {
		switch attr.Key {
		case "weight":
			setFloat(&edge.Weight, attr.Val)
		case "net":
			edge.Net = attr.Val
		case "minlen":
			// minlen=0, meaning "same rank", is not supported; use rank=same
			if n, err := strconv.Atoi(attr.Val); err == nil && n > 0 {
				edge.MinLen = min(n, layout.MaxMinLen)
			}
		case "style":
			edge.Invisible = hasStyle(attr.Val, "invis")
			setLineStyle(&edge.LineStyle, attr.Val)
		case "pos":
			edge.Pos = parseSpline(attr.Val)
		case "lp", "head_lp", "tail_lp":
			if p, ok := parsePoint(attr.Val); ok {
				switch attr.Key {
				case "lp":
					edge.LabelPos = &p
				case "head_lp":
					edge.HeadLabelPos = &p
				case "tail_lp":
					edge.TailLabelPos = &p
				}
			}
		case "label", "headlabel", "taillabel":
			name := edge.From.ID + "--" + edge.To.ID
			if edge.Directed {
				name = edge.From.ID + "->" + edge.To.ID
			}
			label := map[string]*string{"label": &edge.Label, "headlabel": &edge.HeadLabel, "taillabel": &edge.TailLabel}[attr.Key]
			*label = expandLabel(attr.Val, `\E`, name, `\T`, edge.From.ID, `\H`, edge.To.ID, `\G`, graphID)
		case "color":
			setColor(&edge.LineColor, attr.Val)
		case "fontcolor":
			setColor(&edge.FontColor, attr.Val)
		case "arrowhead":
			head = layout.Arrow(attr.Val)
		case "arrowtail":
			tail = layout.Arrow(attr.Val)
		case "headport", "layoutheadport":
			edge.ToField, edge.ToPort = parsePort(attr)
		case "tailport", "layouttailport":
			edge.FromField, edge.FromPort = parsePort(attr)
		case "fontname":
			edge.FontName = attr.Val
		case "fontsize":
			setLength(&edge.FontSize, attr.Val, layout.Point)
		case "pencolor":
			setColor(&edge.LineColor, attr.Val)
		case "penwidth":
			setLength(&edge.LineWidth, attr.Val, layout.Point)
		case "tooltip":
			edge.Tooltip = attr.Val
		}
	}

	switch lastAttr(attrs, "dir") {
	case "back":
		edge.ArrowHead, edge.ArrowTail = layout.ArrowNone, layout.ArrowNormal
	case "both":
		edge.ArrowHead, edge.ArrowTail = layout.ArrowNormal, layout.ArrowNormal
	case "none":
		edge.ArrowHead, edge.ArrowTail = layout.ArrowNone, layout.ArrowNone
	case "forward":
		edge.ArrowHead, edge.ArrowTail = layout.ArrowNormal, layout.ArrowNone
	}

	if head != "" {
		edge.ArrowHead = head
	}
	if tail != "" {
		edge.ArrowTail = tail
	}
}

func setColor(t *layout.Color, value string) {
	if color, ok := layout.ParseColor(value); ok {
		*t = color
	}
}

// parseFloat parses a number and scales it by unit; NaN and values that
// are infinite once scaled are rejected like unparsable ones
func parseFloat(value string, unit layout.Length) (float64, bool) {
	v, err := strconv.ParseFloat(value, 64)
	v *= float64(unit)
	return v, err == nil && !math.IsNaN(v) && !math.IsInf(v, 0)
}

func setFloat(t *float64, value string) {
	if v, ok := parseFloat(value, 1); ok {
		*t = v
	}
}

func setLength(t *layout.Length, value string, unit layout.Length) {
	if v, ok := parseFloat(value, unit); ok {
		*t = layout.Length(v)
	}
}

// hasStyle reports whether the comma separated style list contains name
func hasStyle(value, name string) bool {
	for s := range strings.SplitSeq(value, ",") {
		if strings.TrimSpace(s) == name {
			return true
		}
	}
	return false
}

// setLineStyle picks the stroke style out of a comma separated style list
func setLineStyle(t *layout.LineStyle, value string) {
	for s := range strings.SplitSeq(value, ",") {
		switch strings.TrimSpace(s) {
		case "solid":
			*t = layout.Solid
		case "dashed":
			*t = layout.Dashed
		case "dotted":
			*t = layout.Dotted
		case "bold":
			*t = layout.Bold
		}
	}
}

func setShape(t *layout.Shape, value string) {
	switch value {
	case "box", "rect", "rectangle":
		*t = layout.Box
	case "square":
		*t = layout.Square
	case "circle", "doublecircle":
		*t = layout.Circle
	case "ellipse", "oval":
		*t = layout.Ellipse
	case "none", "plaintext", "plain":
		*t = layout.None
	case "point":
		*t = layout.PointShape
	case "diamond":
		*t = layout.Diamond
	case "octagon", "doubleoctagon", "tripleoctagon":
		*t = layout.Octagon
	case "record", "Mrecord":
		*t = layout.Record
	default:
		// a box stands in for the shapes drawn as polygons and the rest
		// that have no drawing of their own yet
		*t = layout.Box
	}
}
