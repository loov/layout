package text

import (
	"math"
	"slices"
	"strings"

	"github.com/loov/layout"
	"github.com/loov/layout/internal/draw"
)

// clusterLabel returns the label of a cluster on one line, as it is
// drawn along the top of the frame
func clusterLabel(cluster *layout.Cluster) string {
	var texts []string
	for _, line := range draw.Lines(draw.PlainLabel(cluster.Label)) {
		texts = append(texts, line.Text)
	}
	return draw.StripStyle(strings.Join(texts, " "))
}

// clusterLabelWidth returns the columns from a cluster's left corner past
// its label: the label between a space on each side, and the corners
func clusterLabelWidth(cluster *layout.Cluster) int {
	return draw.Columns(clusterLabel(cluster)) + 3
}

// edgeLabel returns the label of the edge at index i as text draws it,
// and the cell the layout puts its top left corner in
func (c *canvas) edgeLabel(i int) (label string, x, y int) {
	at := c.l.Edges[i]
	label = draw.PlainLabel(c.l.Graph.Edges[i].Label)
	return label, c.col(at.LabelCenter.X - at.LabelSize.X/2), c.row(at.LabelCenter.Y) - strings.Count(label, "\n")/2
}

// edgeText writes the lines of a label of edge, w cells wide, at x, y
func (c *canvas) edgeText(edge *layout.Edge, lines []draw.Line, x, y, w int) {
	c.pen = pen{font: c.colorOf(edge.FontColor)}

	// each label its own id, so that hug moves it alone: merged edges,
	// and an edge's head and tail labels, share the edge's id
	c.owners = append(c.owners, c.drawn[edge])
	label := edgeID(len(c.owners) - 1)
	for k, line := range lines {
		// within the block of the lines, as there is no box
		width := draw.Columns(line.Text)
		at := x + int(line.Align.Offset(float64(w), float64(width)))
		c.text(at, y+k, line.Text)
		for col := at; col < at+width; col++ {
			if p := c.at(col, y+k); p != nil {
				p.text = label
			}
		}
	}

	// the blanks around the label keep lines from running into it, see
	// free
	for p := range sizedBox(x, y, w, len(lines)).grow(1).cells() {
		if q := c.at(p.X, p.Y); q != nil && q.r == ' ' && !q.solid {
			q.glue = true
		}
	}
}

// endLabel writes a head or tail label of edge right beside its line,
// drawn along path from the end it labels, as near that end as there are
// blank cells for it, on the side nearer center, where the layout put it.
// Where no place along the line has a blank ring around the text, as among
// many lines side by side, the text goes where it has its own cells, and
// failing that in the nearest blank cells.
func (c *canvas) endLabel(edge *layout.Edge, label string, center layout.Vector, path []point) {
	if label == "" {
		return
	}
	label = draw.PlainLabel(label)
	lines := draw.Lines(label)
	w, h := draw.TextColumns(label), len(lines)
	want := point{c.col(center.X), c.row(center.Y)}

	// blank cells for the text, and with ring, around them no box nor
	// other line than its own edge's
	id := c.drawn[edge]
	blank := func(x, y int, ring bool) bool {
		text := sizedBox(x, y, w, h)
		for at := range text.grow(1).cells() {
			p := c.at(at.X, at.Y)
			inside := text.contains(at)
			switch {
			case p == nil:
				return false
			case inside && (p.r != ' ' || p.solid || p.glue || p.lines != 0):
				return false
			case !inside && ring && (p.solid || p.text != 0):
				return false
			}
			if _, other := p.linesBy(id); !inside && ring && other {
				return false
			}
		}

		return true
	}

	// the cells of the line from the end, past the end on the box
	cells := pathCells(nil, path)
	if len(cells) > 0 {
		cells = cells[1:]
	}

	// past halfway it reads as the other end's
	cells = cells[:(len(cells)+1)/2]
	for _, ring := range []bool{true, false} {
		fits := func(x, y int) bool { return blank(x, y, ring) }
		if c.endText(edge, lines, w, h, want, cells, fits) {
			return
		}
	}

	// no room beside its line near the end: the nearest blank cells
	x, y := c.nearestBlank(want.X-w/2, want.Y-h/2, w, h)
	c.edgeText(edge, lines, x, y, w)
}

// endText writes lines, w cells wide and h tall, beside the first of cells
// where blank has room for them, the side nearer want first; it reports
// whether it found one
func (c *canvas) endText(edge *layout.Edge, lines []draw.Line, w, h int, want point, cells []point, blank func(x, y int) bool) bool {
	for k, p := range cells {
		if turnsAt(cells, k) {
			continue
		}

		// beside the line: on either side of a column, above or below
		// a row, the side nearer where the layout put it first
		var spots []point
		if alongColAt(cells, k) {
			spots = []point{{p.X + 1, p.Y - h/2}, {p.X - w, p.Y - h/2}}
		} else {
			spots = []point{{p.X - w/2, p.Y - h}, {p.X - w/2, p.Y + 1}}
		}
		// from the middle of the text
		dist := func(s point) int { return s.add(point{w / 2, h / 2}).dist(want) }
		if dist(spots[1]) < dist(spots[0]) {
			spots[0], spots[1] = spots[1], spots[0]
		}
		for _, s := range spots {
			if blank(s.X, s.Y) {
				c.edgeText(edge, lines, s.X, s.Y, w)
				return true
			}
		}
	}

	return false
}

// turnsAt reports whether the line along cells turns at cells[k]: the
// cells before and after it are on neither one row nor one column
func turnsAt(cells []point, k int) bool {
	return k > 0 && k+1 < len(cells) && !straight(cells[k-1], cells[k+1])
}

// alongColAt reports whether the line along cells runs along a column at
// cells[k], to the cell after it or from the one before
func alongColAt(cells []point, k int) bool {
	return k+1 < len(cells) && sameCol(cells[k+1], cells[k]) || k > 0 && sameCol(cells[k-1], cells[k])
}

// reversed returns the cells of a path from its last to its first
func reversed(path []point) []point {
	out := slices.Clone(path)
	slices.Reverse(out)
	return out
}

// centered returns the column that centers line between the columns x0
// and x1 of the borders around it
func centered(x0, x1 int, line string) int {
	return (x0 + x1 + 1 - draw.Columns(line)) / 2
}

// placed returns the column that line starts at between the columns x0
// and x1 of the borders around it: centered, or a space in from the side
// it goes against
func placed(x0, x1 int, line draw.Line) int {
	switch line.Align {
	case draw.Left:
		return x0 + 2
	case draw.Right:
		return x1 - 1 - draw.Columns(line.Text)
	}

	return centered(x0, x1, line.Text)
}

// drawLabels writes edge and cluster labels over everything else; paths
// are the cells of the edges
func (c *canvas) drawLabels(paths [][]point) {
	graph := c.l.Graph
	for i, edge := range graph.Edges {
		if edge.Label != "" && !edge.Invisible {
			label, x, y := c.edgeLabel(i)
			lines := draw.Lines(label)
			w := draw.TextColumns(label)
			x, y = c.besideEdge(x, y, w, len(lines), paths[i], c.drawn[edge])
			c.edgeText(edge, lines, x, y, w)
		}
	}

	for i, edge := range graph.Edges {
		if edge.Invisible || len(paths[i]) < 2 {
			continue
		}
		at := c.l.Edges[i]
		c.endLabel(edge, edge.HeadLabel, at.HeadLabelCenter, reversed(paths[i]))
		c.endLabel(edge, edge.TailLabel, at.TailLabelCenter, paths[i])
	}

	for i, cluster := range graph.Clusters {
		if cluster.Label == "" || cluster.Invisible {
			continue
		}

		// the label goes on the frame after tidying, see frameLabels, at
		// the first place along the top, else along the bottom, where the
		// lines that cross the frame fall on spaces of it; tidying keeps
		// those cells
		b := c.clusterBox(i)
		text := " " + clusterLabel(cluster) + " "
		runes := cellRunes(text)
		fits := func(x, y int) bool {
			for j, r := range runes {
				p := c.at(x+j, y)
				if p == nil || x+j >= b.Max.X || !dashedHorizontal(p.r) && !(r == ' ' && p.lines&(up|down) != 0) {
					return false
				}
			}
			return true
		}
		placed := false
		for _, y := range []int{b.Min.Y, b.Max.Y} {
			for x := b.Min.X + 1; x < b.Max.X && !placed; x++ {
				if fits(x, y) {
					for j := range runes {
						c.at(x+j, y).need = int16(len(runes))
					}
					c.at(x, y).label = clusterID(i + 1)
					placed = true
				}
			}
		}

		if placed {
			continue
		}
		c.pen = pen{}
		c.text(b.Min.X+1, b.Min.Y, text)
	}
}

// frameLabels writes the cluster labels at the cells marked for them on the
// tidied grid, see drawLabels
func (c *canvas) frameLabels(g grid) {
	for _, row := range g {
		for x := range row {
			id := row[x].label
			if id == 0 {
				continue
			}
			for _, r := range cellRunes(" " + clusterLabel(c.l.Graph.Clusters[id-1]) + " ") {
				if row[x].lines&(up|down) == 0 {
					// a line that crosses the frame, on a space, stays
					row[x].r = r
					row[x].fg = 0
				}
				x++
			}
		}
	}
}

// besideEdge places a label w cells wide and h tall at x, y against its
// edge, drawn along path with id: where nearEdge moves it, or against the
// edge from another side where the lines of other edges are further from
// it, so that it reads as its edge's
func (c *canvas) besideEdge(x, y, w, h int, path []point, id edgeID) (int, int) {
	bx, by, against := c.nearEdge(x, y, w, h, path, point{})
	best := c.apart(bx, by, w, h, id)
	for _, side := range []point{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
		if against && best >= 2 {
			// against its edge with two blank cells to any other, which
			// is clearly its own; moving it gains nothing and can keep
			// tidying from narrowing the drawing
			break
		}
		if sx, sy, ok := c.nearEdge(x, y, w, h, path, side); ok {
			if d := c.apart(sx, sy, w, h, id); d > best {
				bx, by = sx, sy
				best = d
			}
		}
	}

	if !c.blank(bx, by, w, h) {
		// the text would cover lines, which cuts the edges: the nearest
		// blank place right beside its own edge instead, see freeBeside
		bx, by = c.freeBeside(x, y, w, h, path)
	}
	return bx, by
}

// freeBeside returns the place for a label w cells wide and h tall,
// nearest x, y, where it covers nothing: right beside its edge, drawn
// along path, on either side of a column of it or above or below a row,
// or else anywhere; x, y when there is none
func (c *canvas) freeBeside(x, y, w, h int, path []point) (int, int) {
	cells := pathCells(nil, path)
	if len(cells) > 0 {
		cells = cells[:len(cells)-1] // the cells steps leave from
	}
	type spot struct{ x, y, dist int }
	var spots []spot
	add := func(sx, sy int) {
		spots = append(spots, spot{sx, sy, point{sx, sy}.dist(point{x, y})})
	}
	// Consecutive cells on one run share all but one alignment.
	// Visit only the new one, preserving the order of distance ties.
	for k, p := range cells {
		vertical := alongColAt(cells, k)
		n := w
		if vertical {
			n = h
		}
		lo, hi := 0, n
		if k > 0 && vertical == alongColAt(cells, k-1) {
			prev := cells[k-1]
			if vertical && p.X == prev.X || !vertical && p.Y == prev.Y {
				if p.X > prev.X || p.Y > prev.Y {
					hi = 1
				} else {
					lo = n - 1
				}
			}
		}
		for d := lo; d < hi; d++ {
			if vertical {
				add(p.X+1, p.Y-d)
				add(p.X-w, p.Y-d)
			} else {
				add(p.X-d, p.Y-h)
				add(p.X-d, p.Y+1)
			}
		}
	}

	slices.SortStableFunc(spots, func(a, b spot) int { return a.dist - b.dist })
	for _, s := range spots {
		if c.blank(s.x, s.y, w, h) {
			return s.x, s.y
		}
	}

	// nowhere beside the edge
	return c.nearestBlank(x, y, w, h)
}

// nearestBlank returns the place for a text w cells wide and h tall
// nearest x, y where it covers nothing; x, y when there is none
func (c *canvas) nearestBlank(x, y, w, h int) (int, int) {
	for d := 0; d < c.w+c.h; d++ {
		for dy := -d; dy <= d; dy++ {
			for _, dx := range []int{d - abs(dy), abs(dy) - d} {
				if c.blank(x+dx, y+dy, w, h) {
					return x + dx, y + dy
				}
			}
		}
	}

	return x, y
}

// apart returns how many blank cells at least separate a label w cells
// wide and h tall at x, y from the lines of edges other than id, up to 3
func (c *canvas) apart(x, y, w, h int, id edgeID) int {
	text := sizedBox(x, y, w, h)
	for d := range 3 {
		nearer := text.grow(d) // see the rings before
		for at := range text.grow(d + 1).cells() {
			if nearer.contains(at) {
				continue
			}
			p := c.at(at.X, at.Y)
			if p == nil || p.lines == 0 || p.frame {
				continue
			}
			if _, other := p.linesBy(id); other {
				return d
			}
		}
	}

	return 3
}

// nearEdge moves a label w cells wide and h tall at x, y toward its edge,
// drawn along path, toward side when it is set, while a blank row or
// column separates them and the cells it moves into are blank. It reports
// whether the label ends against the edge. The layout keeps labels an
// edge padding from their edge, which is a whole row in text, and
// rounding can leave a blank row between them.
func (c *canvas) nearEdge(x, y, w, h int, path []point, side point) (int, int, bool) {
	cells := pathCells(nil, path)
	if len(cells) == 0 && len(path) > 0 {
		cells = append(cells, path[len(path)-1]) // a path of one cell
	}
	for range c.h + c.w {
		// the nearest cell of the edge above or below the label, or
		// beside it on its rows, in blank cells between
		label := sizedBox(x, y, w, h)
		dir, gap := point{}, math.MaxInt
		for _, p := range cells {
			d, n := label.sideOf(p)
			if d.isZero() || !side.isZero() && d != side {
				continue // not straight out from the label, or not on side
			}
			if n < gap {
				dir, gap = d, n
			}
		}

		if gap <= 0 || gap == math.MaxInt || !c.blank(x+dir.X, y+dir.Y, w, h) {
			return x, y, gap <= 0
		}
		x, y = x+dir.X, y+dir.Y
	}

	return x, y, false
}

// blank reports whether the w by h cells from x, y are empty
func (c *canvas) blank(x, y, w, h int) bool {
	for at := range sizedBox(x, y, w, h).cells() {
		if p := c.at(at.X, at.Y); p == nil || p.r != ' ' || p.solid {
			return false
		}
	}

	return true
}

// hug moves a label that another edge's line runs right beside a cell
// over onto its own edge's line, where tidying leaves that a blank cell
// away from it: next to the other line, it should touch its own. A label
// that no line of its own edge comes within two cells of, as straighten
// slides lines without their labels, moves across blanks to the nearest
// one, a blank short of it. owners holds the edge of each label id.
func hug(g grid, owners []edgeID) {
	boxes, inked, ids := labelBoxes(g)
	for _, id := range ids {
		b := boxes[id]
		edge := owners[id]
		if v, ok := inked[id]; ok && pullToOwn(g, b, v, edge) {
			continue
		}
		stepOffOther(g, b, edge)
	}
}

// labelBoxes returns the box of every label in g, and of its characters
// without the blanks around them, and the labels in reading order, which
// is the order they move in, as one can take the cell another wants
func labelBoxes(g grid) (boxes, inked map[edgeID]cellBox, ids []edgeID) {
	boxes = map[edgeID]cellBox{}
	inked = map[edgeID]cellBox{}
	grow := func(boxes map[edgeID]cellBox, id edgeID, r, x int) {
		b, ok := boxes[id]
		if !ok {
			b = cellBox{point{x, r}, point{x, r}}
		}
		boxes[id] = cellBox{point{min(b.Min.X, x), min(b.Min.Y, r)}, point{max(b.Max.X, x), max(b.Max.Y, r)}}
	}

	for r, row := range g {
		for x, c := range row {
			if c.text == 0 {
				continue
			}
			if _, ok := boxes[c.text]; !ok {
				ids = append(ids, c.text)
			}
			grow(boxes, c.text, r, x)
			if c.r != ' ' {
				grow(inked, c.text, r, x)
			}
		}
	}

	return boxes, inked, ids
}

// pullToOwn moves the label in b, with its characters in v, across blanks
// to a blank short of the nearest line of edge, when none comes within two
// cells of it; it reports whether none did
func pullToOwn(g grid, b, v cellBox, edge edgeID) bool {
	near := false
	for _, dir := range []uint8{up, down, left, right} {
		for n := 1; n <= 2 && !near; n++ {
			near, _ = linesIn(g, cellsOut(v, dir, n), edge)
		}
	}
	if near {
		return false
	}

	to, dist := uint8(0), 0
	for _, dir := range []uint8{left, right, up, down} {
		for n := 1; dist == 0 || n < dist; n++ {
			cells := cellsOut(v, dir, n)
			if own, other := linesIn(g, cells, edge); own && !other {
				to, dist = dir, n
				break
			}
			if !passable(g, cells, b) {
				break
			}
		}
	}
	if dist > 0 {
		shiftBox(g, b, to, dist-2)
	}
	return true
}

// stepOffOther moves the label in b a cell onto a line of edge two cells
// away, when the line of another edge runs right beside it
func stepOffOther(g grid, b cellBox, edge edgeID) {
	var ring []point
	for _, dir := range []uint8{up, down, left, right} {
		ring = append(ring, cellsOut(b, dir, 1)...)
	}
	if _, other := linesIn(g, ring, edge); !other {
		return
	}
	for _, dir := range []uint8{left, right, up, down} {
		if near, _ := linesIn(g, cellsOut(b, dir, 1), edge); near {
			continue
		}
		if own, _ := linesIn(g, cellsOut(b, dir, 2), edge); !own {
			continue
		}
		if !passable(g, cellsOut(b, dir, 1), b) {
			continue
		}
		shiftBox(g, b, dir, 1)
		return
	}
}

// linesIn reports whether lines of edge id, and of other edges, run in
// the cells of g, leaving out frames and text
func linesIn(g grid, cells []point, id edgeID) (own, other bool) {
	for _, p := range cells {
		c := g.at(p.X, p.Y)
		if c == nil || c.frame || c.text != 0 {
			continue
		}
		o, x := c.linesBy(id)
		own, other = own || o, other || x
	}

	return own, other
}

// cellsOut returns the cells of the side of b toward dir, n cells out
func cellsOut(b cellBox, dir uint8, n int) []point {
	var cells []point
	switch dir {
	case left, right:
		x := b.Min.X - n
		if dir == right {
			x = b.Max.X + n
		}
		for r := b.Min.Y; r <= b.Max.Y; r++ {
			cells = append(cells, point{x, r})
		}
	default:
		r := b.Min.Y - n
		if dir == down {
			r = b.Max.Y + n
		}
		for x := b.Min.X; x <= b.Max.X; x++ {
			cells = append(cells, point{x, r})
		}
	}

	return cells
}

// shiftBox moves the cells of b in g n cells toward dir
func shiftBox(g grid, b cellBox, dir uint8, n int) {
	cells := []cell{}
	for p := range b.cells() {
		cells = append(cells, g[p.Y][p.X])
		g[p.Y][p.X] = cell{r: ' ', glue: true}
	}
	i := 0
	for p := range b.cells() {
		g[p.Y+n*dy(dir)][p.X+n*dx(dir)] = cells[i]
		i++
	}
}

// passable reports whether a label in b can move over cells of g
func passable(g grid, cells []point, b cellBox) bool {
	return !slices.ContainsFunc(cells, func(p point) bool {
		if b.contains(p) {
			return false // the blanks of the label itself
		}
		c := g.at(p.X, p.Y)
		return c == nil || !blankCell(*c) && !c.glue || c.solid
	})
}
