package text

import (
	"cmp"
	"math"
	"slices"

	"github.com/loov/layout"
	"github.com/loov/layout/internal/draw"
)

// record draws field texts in their boxes, see placed, with dividers between
// sibling fields; row maps the top and bottom of fields to the rows of the
// borders and dividers around them
func (c *canvas) record(rec *draw.Record, origin layout.Vector, col, row func(layout.Length) int) {
	if rec.Leaf() {
		x0, y0 := col(origin.X+layout.Length(rec.X0)), row(origin.Y+layout.Length(rec.Y0))
		x1, y1 := col(origin.X+layout.Length(rec.X1)), row(origin.Y+layout.Length(rec.Y1))
		lines := draw.Lines(rec.Text)
		for i, line := range lines {
			c.text(placed(x0, x1, line), (y0+y1)/2-(len(lines)-1)/2+i, line.Text)
		}
		return
	}

	// dividers first, so that field texts win when rows are too coarse
	for i, field := range rec.Fields {
		if i == 0 {
			continue
		}
		if rec.Vertical {
			y := row(origin.Y + layout.Length(field.Y0))
			for x := col(origin.X+layout.Length(field.X0)) + 1; x < col(origin.X+layout.Length(field.X1)); x++ {
				c.set(x, y, '─')
			}
		} else {
			x := col(origin.X + layout.Length(field.X0))
			for y := row(origin.Y+layout.Length(field.Y0)) + 1; y < row(origin.Y+layout.Length(field.Y1)); y++ {
				c.set(x, y, '│')
			}
		}
	}

	for _, field := range rec.Fields {
		c.record(field, origin, col, row)
	}
}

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

// clusterBox returns the cells of the frame of the cluster at index i
func (c *canvas) clusterBox(i int) cellBox {
	cluster := c.l.Graph.Clusters[i]
	box := c.l.Clusters[i]
	x0, y0 := c.col(box.TopLeft.X), c.row(box.TopLeft.Y)
	x1, y1 := c.col(box.BottomRight.X), c.row(box.BottomRight.Y)
	if cluster.Label != "" {
		// the label fits, spaced, between the corners; layouts not made
		// for text can fall a few cells short
		x1 = max(x1, x0+clusterLabelWidth(cluster))
	}
	return cellBox{point{x0, y0}, point{x1, y1}}
}

// drawCluster draws the dashed frame and fill of the cluster at index i
func (c *canvas) drawCluster(i int) {
	cluster := c.l.Graph.Clusters[i]
	b := c.clusterBox(i)
	x0, y0, x1, y1 := b.Min.X, b.Min.Y, b.Max.X, b.Max.Y
	c.ids++
	c.pen = pen{ink: c.colorOf(cluster.LineColor), dashed: true, edge: c.ids, frame: true}
	c.fill(x0, y0, x1, y1, c.colorOf(cluster.FillColor))
	c.frame(x0, y0, x1, y1)
}

// peripheryGap matches the layout's distance between a node's outlines
const peripheryGap = 4 * layout.Point

// nodeBox returns the cells of the box of a node, which holds its label
// with a space on either side; a dot takes one cell
func (c *canvas) nodeBox(node *layout.Node) cellBox {
	box := c.l.Node(node)
	if box.Shape == layout.PointShape {
		x, y := c.col(box.Center.X), c.row(box.Center.Y)
		return cellBox{point{x, y}, point{x, y}}
	}

	// a double outline takes the cells of a single one, so the room the
	// layout reserves for extra outlines stays outside the box
	inset := layout.Length(max(node.Peripheries-1, 0)) * peripheryGap
	x0, y0 := c.col(box.Left()+inset), c.row(box.Top()+inset)
	x1, y1 := c.col(box.Right()-inset), c.row(box.Bottom()-inset)
	label := draw.PlainLabel(box.Label)
	w, h := draw.LabelBox(label)
	if box.Shape == layout.None {
		w, h = draw.PlainBox(label) // no outline to keep the text off
	}

	// the box must hold the label and have distinct edges
	if box.Shape != layout.Record {
		x1 = max(x1, x0+w)
		if unevenSpare(x0, x1, label) {
			x0, x1 = c.evenLabel(node, x0, y0, x1, y1)
		}
	}
	if box.Shape == layout.Diamond && c.safe {
		// of steps, see stepDiamond, or small without a label
		cols, rows := 4, 2
		if k := draw.StepDiamondSteps(label); label != "" {
			cols, rows = 4*k+2, 2*k+2
		}
		x0, y0 = (x0+x1+1-cols)/2, (y0+y1+1-rows)/2
		return sizedBox(x0, y0, cols, rows)
	}
	if box.Shape == layout.Diamond {
		// pointed when every point has at most one end, see diamond,
		// else, and without a label, with its points on the corners of
		// cells, see cornerDiamond
		c.pointed[node] = label != "" && c.pointsFor(node)
		if c.pointed[node] {
			k := draw.DiamondSteps(label)
			x0, y0 = (x0+x1)/2-(2*k-1), (y0+y1)/2-k
			return sizedBox(x0, y0, 4*k-1, 2*k+1)
		}
		k := draw.CornerDiamondSteps(label)
		x0, y0 = (x0+x1+1)/2-2*k, (y0+y1+1)/2-k
		return sizedBox(x0, y0, 4*k, 2*k)
	}
	x1 = max(x1, x0+2)
	y1 = max(y1, y0+2)
	if box.Shape == layout.Record {
		y1 = max(y1, y0+draw.RecordRows(layoutRecord(c.l.Graph, node, box))+1)
	} else {
		y1 = max(y1, y0+h)
	}
	if !c.sideways() {
		// a cell for every end along the top and bottom between the
		// corners, as the layout reserves, which rounding can fall a
		// cell short of
		top, bottom := c.sideEnds(node, y0, y1)
		x1 = max(x1, x0+max(len(top), len(bottom))+1)
		if box.Shape == layout.Octagon {
			x1 = max(x1, x0+max(len(top), len(bottom))+3) // past the slanted corners
		}
	}
	return cellBox{point{x0, y0}, point{x1, y1}}
}

// sideEnd is where an edge ends along the top or bottom of a node, in
// cells, and whether it goes on straight past the first bend
type sideEnd struct {
	exact    float64
	straight bool
}

// sideEnds returns the ends of edges along the top and the bottom of a
// node whose box is on rows y0 to y1, and of edges that come straight
// down or up to it
func (c *canvas) sideEnds(node *layout.Node, y0, y1 int) (top, bottom []sideEnd) {
	add := func(path layout.Path) {
		p := path[0]
		// straight on past the first bend, see spreadSides
		straight := len(path) < 3 || (path[2].X-path[1].X).Abs() < 0.01
		e := sideEnd{c.exactCol(p.X), straight}
		// an end straight down onto a rounder outline, which curves
		// below the top, ends on the top of the box too, see spreadSides
		vertical := len(path) > 1 && (path[1].X-p.X).Abs() < 0.01
		switch r := c.row(p.Y); {
		case r <= y0 || vertical && path[1].Y < p.Y:
			top = append(top, e)
		case r >= y1 || vertical && path[1].Y > p.Y:
			bottom = append(bottom, e)
		}
	}

	for i, edge := range c.l.Graph.Edges {
		path := c.l.Edges[i].Path
		if len(path) == 0 {
			continue
		}
		if edge.From == node {
			add(path)
		}
		if edge.To == node {
			back := slices.Clone(path)
			slices.Reverse(back)
			add(back)
		}
	}

	return top, bottom
}

// unevenSpare reports whether text between the borders at columns x0 and
// x1 leaves an odd number of spare columns around it, which can't be
// split evenly, of at least 3
func unevenSpare(x0, x1 int, text string) bool {
	spare := x1 - x0 - 1 - draw.TextColumns(text)
	return spare >= 3 && spare%2 == 1
}

// evenLabel gives back one of an odd number of spare cells, which can't be
// split evenly around the label of node, on a side that no edge ends next
// to on the top or bottom, where spreadSides puts them; ends on the sides
// move onto them. It returns the new left and right columns of the box.
func (c *canvas) evenLabel(node *layout.Node, x0, y0, x1, y1 int) (int, int) {
	top, bottom := c.sideEnds(node, y0, y1)
	if max(len(top), len(bottom)) > x1-x0-2 {
		return x0, x1 // the ends need every cell between the corners
	}
	lo, hi := x1, x0 // the columns of the edge ends
	for _, ends := range [][]sideEnd{top, bottom} {
		slices.SortFunc(ends, func(a, b sideEnd) int { return cmp.Compare(a.exact, b.exact) })
		cells := make([]int, len(ends))
		exact := make([]float64, len(ends))
		fixed := make([]bool, len(ends))
		for n, e := range ends {
			cells[n] = int(e.exact + 0.5)
			exact[n] = e.exact
			fixed[n] = e.straight
		}
		packEnds(cells, exact, fixed)
		for _, x := range cells {
			lo, hi = min(lo, x), max(hi, x)
		}
	}

	switch {
	case hi < x1-1:
		x1--
	case lo > x0+1:
		x0++
	}

	return x0, x1
}

// drawNode draws a node in its box, see nodeBox, and marks the box solid
// so that edges don't draw over it; an invisible node only keeps its box
// clear
func (c *canvas) drawNode(node *layout.Node) {
	graph := c.l.Graph
	box := c.l.Node(node)
	b := c.boxes[node]
	x0, y0, x1, y1 := b.Min.X, b.Min.Y, b.Max.X, b.Max.Y
	if box.Shape == layout.PointShape {
		// an invisible point keeps its cell, where its edges end, as
		// invisible boxes keep theirs
		if !node.Invisible {
			c.pen = pen{ink: c.colorOf(node.LineColor)}
			if node.FillColor != nil {
				c.pen.ink = c.colorOf(node.FillColor)
			}
			c.set(x0, y0, '●')
		}
		if p := c.at(x0, y0); p != nil {
			p.solid = true
			p.node = c.nodes[node]
		}
		c.hold(x0, y0) // no line through the blank frame
		return
	}
	c.pen = pen{ink: c.colorOf(node.LineColor), font: c.colorOf(node.FontColor)}
	if !node.Invisible {
		c.fill(x0, y0, x1, y1, c.colorOf(node.FillColor))
	}
	for p := range b.cells() {
		c.set(p.X, p.Y, ' ')
		// the blank frame of a node without outline is where its
		// edges end, drawn up to its text
		frame := !b.inside(p)
		if q := c.at(p.X, p.Y); q != nil && !(frame && box.Shape == layout.None && !node.Invisible) {
			q.solid = true
			q.node = c.nodes[node]
		}
		if !frame {
			c.hold(p.X, p.Y) // blanks inside a box are part of it
		}
	}

	if node.Invisible {
		return
	}

	// rounded corners for round shapes and Auto, a rounded box; there
	// are no rounded double corners
	style := "┌┐└┘─│"
	switch {
	case box.Shape == layout.None:
		style = "      "
	case node.Peripheries > 1:
		style = "╔╗╚╝═║" // like double circles, of any shape
	case box.Shape == layout.Circle, box.Shape == layout.Ellipse, box.Shape == layout.Auto:
		style = "╭╮╰╯─│"
	}

	switch box.Shape {
	case layout.Octagon:
		c.octagon(x0, y0, x1, y1)
	case layout.Diamond:
		c.drawDiamond(node)
		return
	default:
		c.rect(x0, y0, x1, y1, style)
	}

	if box.Shape == layout.Record {
		rec := layoutRecord(graph, node, box)
		c.evenRecord(rec, box.TopLeft())
		// the fields take whole rows, see fitRows, in place of their
		// share of the height
		fitRows(rec, y0, y1)
		row := func(v layout.Length) int { return int(math.Round(float64(v))) }
		c.record(rec, layout.Vector{X: box.TopLeft().X}, c.col, row)
		return
	}
	lines := draw.Lines(draw.PlainLabel(box.Label))
	top := (y0 + y1 + 1 - len(lines)) / 2
	if graph.PackEdgeEnds && c.sideways() {
		top = y0 + 1 // with the main path, along the first row
	}
	for i, line := range lines {
		c.text(placed(x0, x1, line), top+i, line.Text)
	}
}

// drawDiamond draws the outline of the diamond of node in its box, see
// nodeBox, and its label
func (c *canvas) drawDiamond(node *layout.Node) {
	label := c.l.Node(node).Label
	b := c.boxes[node]
	x0, y0, x1, y1 := b.Min.X, b.Min.Y, b.Max.X, b.Max.Y
	k := c.diamondSteps(node)
	lines := draw.Lines(draw.PlainLabel(label))
	top := y0 + k - (len(lines)-1)/2
	switch {
	case c.safe && label == "":
		c.smallDiamond(x0, y0)
	case c.safe:
		c.stepDiamond(x0, y0, x1, y1, k)
	case c.pointed[node]:
		c.diamond(x0, y0, x1, y1, k)
	default:
		c.cornerDiamond(x0, y0, y1, k)
		top = y0 + k - (len(lines)+1)/2
	}

	for i, line := range lines {
		c.text(placed(x0, x1, line), top+i, line.Text)
	}
}

// diamondSteps returns the steps of the diamond drawn in the box of node:
// of stepDiamond, of diamond when pointed, else of cornerDiamond, in whose
// cells smallDiamond draws
func (c *canvas) diamondSteps(node *layout.Node) int {
	b := c.boxes[node]
	h := b.Max.Y - b.Min.Y
	switch {
	case c.safe && c.l.Node(node).Label != "":
		return (h - 1) / 2
	case c.pointed[node]:
		return h / 2
	}
	return (h + 1) / 2
}

// fitRows sets the tops and bottoms of the fields of rec to rows from y0
// to y1, the rows of the borders around it: fields stacked top to bottom
// take the rows their text needs and a row for the divider between them,
// see draw.RecordRows, and share the rows to spare in turn
func fitRows(rec *draw.Record, y0, y1 int) {
	rec.Y0, rec.Y1 = float64(y0), float64(y1)
	if !rec.Vertical {
		for _, field := range rec.Fields {
			fitRows(field, y0, y1)
		}
		return
	}
	n := len(rec.Fields)
	need := make([]int, n)
	spare := y1 - y0 - 1 - (n - 1)
	for i, field := range rec.Fields {
		need[i] = draw.RecordRows(field)
		spare -= need[i]
	}
	for i := 0; spare > 0 && n > 0; i = (i + 1) % n {
		need[i]++
		spare--
	}
	at := y0
	for i, field := range rec.Fields {
		fitRows(field, at, at+need[i]+1)
		at += need[i] + 1
	}
}

// evenRecord moves the divider after a field a column left when the
// field's text would have an odd number of spare columns around it, so
// that the text is centered; the field after takes the column.
func (c *canvas) evenRecord(rec *draw.Record, origin layout.Vector) {
	for i, field := range rec.Fields {
		if !rec.Vertical && i+1 < len(rec.Fields) && field.Leaf() {
			x0, x1 := c.col(origin.X+layout.Length(field.X0)), c.col(origin.X+layout.Length(field.X1))
			if unevenSpare(x0, x1, field.Text) {
				x := field.X1 - float64(c.cellW)
				field.X1 = x
				setLeft(rec.Fields[i+1], x)
			}
		}
		c.evenRecord(field, origin)
	}
}

// setLeft moves the left edge of a field and of the fields along it
func setLeft(rec *draw.Record, x float64) {
	rec.X0 = x
	for i, field := range rec.Fields {
		if rec.Vertical || i == 0 {
			setLeft(field, x)
		}
	}
}

// octagon draws the outline of an octagon in the box x0, y0 to x1, y1,
// along the sides of the cells: slanted corners a cell in, see sideCells
//
//	 ╱▔▔▔▔▔╲
//	▕  lbl  ▏
//	 ╲▁▁▁▁▁╱
func (c *canvas) octagon(x0, y0, x1, y1 int) {
	for x := x0 + 2; x <= x1-2; x++ {
		c.set(x, y0, '▔')
		c.set(x, y1, '▁')
	}
	for y := y0 + 1; y < y1; y++ {
		c.set(x0, y, '▕')
		c.set(x1, y, '▏')
	}
	c.set(x0+1, y0, '╱')
	c.set(x1-1, y0, '╲')
	c.set(x0+1, y1, '╲')
	c.set(x1-1, y1, '╱')
}

// diamond draws the outline of a diamond of k steps, see
// draw.DiamondSteps, in the box x0, y0 to x1, y1 of its 4k-1 columns and
// 2k+1 rows: slopes of two columns a row between points in the middles of
// the sides of cells, where the lines of edges join them, see sideCells
//
//	   🯞
//	 🯐🯑 🯒🯓
//	🯝 lbl 🯟
//	 🯒🯓 🯐🯑
//	   🯜
func (c *canvas) diamond(x0, y0, x1, y1, k int) {
	mid := x0 + 2*k - 1
	c.set(mid, y0, '🯞')
	c.set(mid, y1, '🯜')
	c.set(x0, y0+k, '🯝')
	c.set(x1, y0+k, '🯟')
	for r := 1; r < k; r++ {
		for _, cell := range []struct {
			x, y int
			r    rune
		}{
			{mid - 2*r, y0 + r, '🯐'},
			{mid - 2*r + 1, y0 + r, '🯑'},
			{mid + 2*r - 1, y0 + r, '🯒'},
			{mid + 2*r, y0 + r, '🯓'},
			{mid - 2*r, y1 - r, '🯒'},
			{mid - 2*r + 1, y1 - r, '🯓'},
			{mid + 2*r - 1, y1 - r, '🯐'},
			{mid + 2*r, y1 - r, '🯑'},
		} {
			c.set(cell.x, cell.y, cell.r)
		}
	}
}

// stepDiamond draws the outline of a diamond of k steps, see
// draw.StepDiamondSteps, in the box x0, y0 to x1, y1 of its 4k+2 columns
// and 2k+2 rows, with characters that most fonts have, see
// Options.NoLegacyGlyphs: two columns a row, along the sides of the cells
//
//	   ▁╱╲▁
//	 ▁╱    ╲▁
//	╱  lbl   ╲
//	╲        ╱
//	 ▔╲    ╱▔
//	   ▔╲╱▔
func (c *canvas) stepDiamond(x0, y0, x1, y1, k int) {
	mid := x0 + 2*k + 1 // the column right of the points
	for r := range k {
		c.set(mid-2-2*r, y0+r, '▁')
		c.set(mid-1-2*r, y0+r, '╱')
		c.set(mid+2*r, y0+r, '╲')
		c.set(mid+1+2*r, y0+r, '▁')
		c.set(mid-2-2*r, y1-r, '▔')
		c.set(mid-1-2*r, y1-r, '╲')
		c.set(mid+2*r, y1-r, '╱')
		c.set(mid+1+2*r, y1-r, '▔')
	}

	c.set(x0, y0+k, '╱')
	c.set(x1, y0+k, '╲')
	c.set(x0, y0+k+1, '╲')
	c.set(x1, y0+k+1, '╱')
}

// smallDiamond draws the small diamond of a node without a label in the
// box of 4 columns and 2 rows from x0, y0, with characters that most fonts
// have, see Options.NoLegacyGlyphs: in the cells of the one cornerDiamond
// draws, with its points where that one has them
//
//	╱╲
//	╲╱
func (c *canvas) smallDiamond(x0, y0 int) {
	for i, row := range []string{" ╱╲ ", " ╲╱ "} {
		for j, r := range []rune(row) {
			if r != ' ' {
				c.set(x0+j, y0+i, r)
			}
		}
	}
}

// cornerDiamond draws the outline of a diamond of k steps, see
// draw.CornerDiamondSteps, in the box x0, y0 to x1, y1 of its 4k columns
// and 2k rows: slopes of two columns a row between points on the corners
// of cells, which the lines of two edges come to, one on either side, see
// sideCells
//
//	   🯐🯑🯒🯓
//	 🯐🯑    🯒🯓
//	🯐🯑  lbl  🯒🯓
//	🯒🯓       🯐🯑
//	 🯒🯓    🯐🯑
//	   🯒🯓🯐🯑
func (c *canvas) cornerDiamond(x0, y0, y1, k int) {
	mid := x0 + 2*k // the column right of the top and bottom points
	for r := range k {
		for _, cell := range []struct {
			x, y int
			r    rune
		}{
			{mid - 2 - 2*r, y0 + r, '🯐'},
			{mid - 1 - 2*r, y0 + r, '🯑'},
			{mid + 2*r, y0 + r, '🯒'},
			{mid + 1 + 2*r, y0 + r, '🯓'},
			{mid - 2 - 2*r, y1 - r, '🯒'},
			{mid - 1 - 2*r, y1 - r, '🯓'},
			{mid + 2*r, y1 - r, '🯐'},
			{mid + 1 + 2*r, y1 - r, '🯑'},
		} {
			c.set(cell.x, cell.y, cell.r)
		}
	}
}

// pointsFor reports whether the ends of the edges of node fit one at each
// point of a diamond: no two on one side of it, the side toward the node
// at the other end, across the ranks, or along a rank for edges in one
func (c *canvas) pointsFor(node *layout.Node) bool {
	center := c.l.Node(node).Center
	var sides [right + 1]int // by direction
	add := func(other *layout.Node) {
		d := c.l.Node(other).Center.Sub(center)
		across, along := d.Y, d.X // across the ranks, and along them
		if c.sideways() {
			across, along = d.X, d.Y
		}
		side := uint8(left)
		switch {
		case across > 0.01:
			side = down
		case across < -0.01:
			side = up
		case along > 0:
			side = right
		}

		if c.sideways() {
			side = transposed(side)
		}
		sides[side]++
	}

	for _, edge := range c.l.Graph.Edges {
		if edge.Invisible {
			continue
		}
		if edge.From == node {
			add(edge.To)
		}
		if edge.To == node {
			add(edge.From)
		}
	}

	return max(sides[up], sides[down], sides[left], sides[right]) <= 1
}

// sideCells returns the first and last cells along the side of the box
// of node where edges can end: between the corners of a box, between the
// slanted corners of an octagon, and at the points of a diamond. along
// is 0 for the top and bottom, and 1 for the left and right sides.
func (c *canvas) sideCells(node *layout.Node, along int) (lo, hi int) {
	b := c.boxes[node]
	lo, hi = b.Min.at(along)+1, b.Max.at(along)-1
	switch c.l.Node(node).Shape {
	case layout.Octagon:
		if along == 0 {
			lo, hi = lo+1, hi-1
		}
	case layout.Diamond:
		k := c.diamondSteps(node)
		if c.safe && c.l.Node(node).Label != "" {
			// the points, see stepDiamond, as ▁ and ▔ lie on the far side
			// of their cells
			if along == 0 {
				return b.Min.X + 2*k, b.Min.X + 2*k + 1
			}
			return b.Min.Y + k, b.Min.Y + k + 1
		}
		if !c.pointed[node] {
			// the cells beside the points, see cornerDiamond, and
			// smallDiamond
			if along == 0 {
				return b.Min.X + 2*k - 1, b.Min.X + 2*k
			}
			return b.Min.Y + k - 1, b.Min.Y + k
		}

		// the points, see diamond
		if along == 0 {
			return b.Min.X + 2*k - 1, b.Min.X + 2*k - 1
		}
		return b.Min.Y + k, b.Min.Y + k
	}

	return lo, hi
}
