package layout

import (
	"cmp"
	"math"
	"slices"

	"github.com/loov/layout/internal/draw"
)

// Compaction takes the room out of a routed layout on its own geometry:
// what can move is pushed together along one axis and then the other,
// while edges stretch and shrink to follow their ends, see
// Options.NoCompact.
//
// It is one-dimensional compaction as in VLSI layout. Along x, node boxes,
// the vertical runs of edges, labels and the sides of clusters are rigid
// objects; the horizontal runs between them are elastic. Every two objects
// that share a row keep their order and at least a gap between them, and
// the least positions that satisfy all of those difference constraints
// give the narrowest drawing; network simplex then shortens the edges at
// that width. Along y the roles swap: the layout is transposed and
// compacted again.

// compactGrid is the grid compaction measures and moves objects on:
// everything moves by whole cells, so a drawing on a grid rounds the
// same. space is the cells from the end of an object to the start of the
// next one that faces it, lineSpace from a line to a node or to its own
// label, and trackSpace from a line to the next; an arrowhead takes
// 2*lineSpace.
type compactGrid struct {
	cell                         Vector
	space, lineSpace, trackSpace int
	// text: objects take the cells format/text draws them in, which
	// can be fewer than the layout keeps for them
	text bool
}

// textGrid returns the grid of a layout made for format/text: its
// cells, with a blank cell between objects, and lines
// in neighboring cells.
func textGrid(graph *Graph) compactGrid {
	return compactGrid{cell: Vector{X: graph.FontSize * draw.CellWidth, Y: graph.LineHeight}, space: 2, lineSpace: 1, trackSpace: 1, text: true}
}

// pointGrid returns the grid for other layouts: finer than the strokes,
// so that rounding to it moves nothing visibly, lines EdgePadding apart
// and other objects NodePadding.
func pointGrid(graph *Graph) compactGrid {
	const perPoint = 4
	return compactGrid{
		cell:       Vector{X: 1.0 / perPoint, Y: 1.0 / perPoint},
		space:      int(graph.NodePadding * perPoint),
		lineSpace:  int(graph.EdgePadding * perPoint),
		trackSpace: int(max(graph.EdgePadding, graph.FontSize) * perPoint), // see lgraph.trackSpace
	}
}

// compact takes the room out from between the objects of l, along x and
// along y until neither shrinks. Nodes of a rank stay in line, unless
// free, see Options.Ranks. Edge paths
// should be orthogonal; a sloped segment moves as a whole with its ends,
// which keeps it but compacts less around it.
func compact(l *Layout, grid compactGrid, free bool) {
	sideways := l.Graph.RankDir.Sideways()
	// how the nodes of the ranks hold along x, and along y
	tieX, tieY := rankFree, rankTie
	if sideways {
		tieX, tieY = rankTie, rankFree
	}
	if free {
		tieX, tieY = min(tieX, rankOrder), min(tieY, rankOrder)
	}

	// a cluster is as wide as its label on the top of its frame, see
	// format/text's clusterLabelWidth, and two cells tall for its frame
	spanX, spanY := make([]int, len(l.Clusters)), make([]int, len(l.Clusters))
	for i, cluster := range l.Graph.Clusters {
		spanY[i] = 2
		if cluster.Label == "" {
			continue
		}
		if !grid.text {
			size := l.Graph.ClusterLabelSize(cluster.Label)
			spanX[i] = int(math.Ceil(float64((size.X + 2*l.Graph.EdgePadding) / grid.cell.X)))
			spanY[i] = max(2, int(math.Ceil(float64(size.Y/grid.cell.Y))))
		} else {
			spanX[i] = draw.Columns(draw.ClusterLabel(cluster.Label)) + 3
		}
	}

	// paths move in place, and an edge listed twice shares its path
	for i := range l.Edges {
		l.Edges[i].Path = slices.Clone(l.Edges[i].Path)
	}
	cell := grid.cell

	// text measures cells from 0, or from where the drawing starts before
	// it; the drawing goes past 0 by whole cells, so that compacting can
	// keep it there and round as text does
	topLeft, _ := l.Bounds()
	translateLayout(l, Vector{
		X: max(0, Length(math.Ceil(float64(-topLeft.X/cell.X)))) * cell.X,
		Y: max(0, Length(math.Ceil(float64(-topLeft.Y/cell.Y)))) * cell.Y,
	})
	crowd := crowded(l, cell)

	// A pass along one axis can clear the way for the other. Passes add
	// no crossings nor overlaps, see TestCompact; checking that with
	// Diagnose after every pass would double the time.
	// A pass lines up the runs of a jog that lies within a cell; the run
	// between them goes, so that the next pass doesn't keep its row.
	simplify := func() {
		for i := range l.Edges {
			l.Edges[i].Path = simplifyPath(l.Edges[i].Path)
		}
	}
	alongX := passAxis{cell: cell, grid: grid, tie: tieX, span: spanX, crowded: crowd}
	alongY := passAxis{cell: Vector{X: cell.Y, Y: cell.X}, grid: grid, tie: tieY, flip: true, span: spanY, crowded: crowd}
	settle := func() {
		for range 4 {
			moved := false
			for _, axis := range []passAxis{alongX, alongY} {
				axis.within(l, func() { moved = compactAxis(l, axis, nil) || moved })
				simplify()
			}
			if !moved {
				break
			}
		}
	}

	settle()

	// A straight run holds the width at its whole length, though what
	// holds it lies on one side in some rows and on the other in others.
	// A jog between them narrows the drawing, but takes a row or column
	// across: it stays when the area drops and Diagnose finds nothing
	// more, see jogAxis.
	best := l.area()
	base := defectsOf(l)

	// try reports whether jogging along x, or y with flip, at the runs
	// that hold the width pays
	try := func(flip, beside bool) bool {
		saved := saveLayout(l)
		axis := alongX
		if flip {
			axis = alongY
		}
		ok := false
		axis.within(l, func() { ok = jogAxis(l, axis, beside) })
		if !ok {
			return false
		}
		simplify()
		settle()
		a := l.area()
		if a < best {
			if d := defectsOf(l); !d.worse(base) {
				best, base = a, d
				return true
			}
		}
		restoreLayout(l, saved)
		return false
	}

	for range 8 {
		// a jog beside a label of its edge can leave the label with the
		// wrong half, see critical; it is tried when the others don't pay
		x := try(false, false) || try(false, true)
		if y := try(true, false) || try(true, true); !x && !y {
			break
		}
	}

	onOutlines(l)
}

// defects counts what a jog must not add, including labels left
// behind when their edge moves.
type defects [8]int

func defectsOf(l *Layout) defects {
	d := Diagnose(l)
	return defects{d.EdgeCrossings, d.EdgeThroughNode, d.NodeOverlaps, d.EdgeOverlaps, d.LabelOverlaps, d.JaggedEdges, d.WavyEdges, d.FarLabels}
}

// worse reports whether d has more of any defect than base
func (d defects) worse(base defects) bool {
	for i := range d {
		if d[i] > base[i] {
			return true
		}
	}
	return false
}

// saveLayout returns a copy of what compaction moves in l
func saveLayout(l *Layout) *Layout {
	out := &Layout{Nodes: slices.Clone(l.Nodes), Edges: slices.Clone(l.Edges), Clusters: slices.Clone(l.Clusters)}
	for i := range out.Edges {
		out.Edges[i].Path = slices.Clone(out.Edges[i].Path)
	}
	return out
}

// restoreLayout puts back what saveLayout saved
func restoreLayout(l, saved *Layout) {
	copy(l.Nodes, saved.Nodes)
	copy(l.Edges, saved.Edges)
	copy(l.Clusters, saved.Clusters)
}

// transposeLayout swaps x and y of everything in l
func transposeLayout(l *Layout) {
	swap := func(v *Vector) { v.X, v.Y = v.Y, v.X }
	for i := range l.Nodes {
		swap(&l.Nodes[i].Center)
		swap(&l.Nodes[i].Size)
	}
	for i := range l.Edges {
		e := &l.Edges[i]
		for j := range e.Path {
			swap(&e.Path[j])
		}
		for _, v := range []*Vector{&e.LabelCenter, &e.LabelSize, &e.HeadLabelCenter, &e.HeadLabelSize, &e.TailLabelCenter, &e.TailLabelSize} {
			swap(v)
		}
	}

	for i := range l.Clusters {
		swap(&l.Clusters[i].TopLeft)
		swap(&l.Clusters[i].BottomRight)
	}
}

// translateLayout moves everything in l by d
func translateLayout(l *Layout, d Vector) {
	for i := range l.Nodes {
		l.Nodes[i].Center = l.Nodes[i].Center.Add(d)
	}
	for i := range l.Edges {
		e := &l.Edges[i]
		for j := range e.Path {
			e.Path[j] = e.Path[j].Add(d)
		}
		for _, v := range []*Vector{&e.LabelCenter, &e.HeadLabelCenter, &e.TailLabelCenter} {
			*v = v.Add(d)
		}
	}

	for i := range l.Clusters {
		l.Clusters[i].TopLeft = l.Clusters[i].TopLeft.Add(d)
		l.Clusters[i].BottomRight = l.Clusters[i].BottomRight.Add(d)
	}
}

// onOutlines puts the ends of edges back on the outlines of ellipses
// and polygons: an end moves with the run it is on, which can slide it
// along such an outline, and into the node
func onOutlines(l *Layout) {
	for i, edge := range l.Graph.Edges {
		path := l.Edges[i].Path
		if len(path) < 2 || edge.From == edge.To {
			continue
		}
		for _, end := range edgeEnds(edge, len(path)) {
			box := l.Nodes[l.nodeIndex[end.node]]
			switch box.Shape {
			case Auto, Box, Square, Record, None, PointShape:
				continue
			}

			// as Diagnose tells an end inside its node, see Shafts
			if node := box.node(); segmentHitsNode(path[end.at], path[end.at], node, -0.5) {
				path[end.at] = node.outlineAlong(path[end.at], path[end.next])
			}
		}
	}
}

// edgeEnd is an end of an edge with a path of n points: the point at
// it, the point next to it, its node, and whether a marker is drawn there
type edgeEnd struct {
	at, next int
	node     *Node
	marked   bool
}

// edgeEnds returns the start and the end of edge, whose path has n
// points
func edgeEnds(edge *Edge, n int) [2]edgeEnd {
	return [2]edgeEnd{{0, 1, edge.From, edge.ArrowTail.Drawn()}, {n - 1, n - 2, edge.To, edge.HeadMarker().Drawn()}}
}

// crowded returns the edges that end where another edge ends, or run
// along one, in the same cells: text draws them apart where there
// is room, so what is beside them keeps the room it has
func crowded(l *Layout, cell Vector) []bool {
	out := make([]bool, len(l.Edges))
	near := func(a, b Vector) bool {
		return (a.X-b.X).Abs() < cell.X/2 && (a.Y-b.Y).Abs() < cell.Y/2
	}

	// along reports whether the segments ab and cd run along each other
	along := func(a, b, c, d Vector) bool {
		overlap := func(a0, a1, b0, b1 Length) bool {
			return max(min(a0, a1), min(b0, b1)) < min(max(a0, a1), max(b0, b1))
		}
		switch {
		case vertical(a, b) && vertical(c, d):
			return (a.X-c.X).Abs() < cell.X/2 && overlap(a.Y, b.Y, c.Y, d.Y)
		case horizontal(a, b) && horizontal(c, d):
			return (a.Y-c.Y).Abs() < cell.Y/2 && overlap(a.X, b.X, c.X, d.X)
		}

		return false
	}

	// O(n²) over the segments of all edges; a sweep would do on big graphs
	for i, p := range l.Edges {
		for j := i + 1; j < len(l.Edges); j++ {
			q := l.Edges[j]
			if len(p.Path) < 2 || len(q.Path) < 2 || !p.Merged.IsZero() && p.Merged == q.Merged {
				continue
			}

			// edges out of one node, or into one, leave it together and
			// fork, and run along each other as they do
			ei, ej := l.Graph.Edges[i], l.Graph.Edges[j]
			fork := ei.From == ej.From || ei.To == ej.To || ei.From == ej.To || ei.To == ej.From
			pe, qe := p.Path[len(p.Path)-1], q.Path[len(q.Path)-1]
			hit := near(p.Path[0], q.Path[0]) && ei.From != ej.From || near(pe, qe) && ei.To != ej.To ||
				near(p.Path[0], qe) || near(pe, q.Path[0])
			for a := 0; a+1 < len(p.Path) && !hit && !fork; a++ {
				for b := 0; b+1 < len(q.Path) && !hit; b++ {
					hit = along(p.Path[a], p.Path[a+1], q.Path[b], q.Path[b+1])
				}
			}
			if hit {
				out[i], out[j] = true, true
			}
		}
	}

	return out
}

// rigid is something rigid along the axis of a pass: it moves with item,
// and covers the cells lo to hi along the axis and c0 to c1 across it
type rigid struct {
	item   int
	lo, hi int
	c0, c1 int
	kind   rigidKind
	index  int // the node, or the edge of a run or label
	group  int // which run of the edge, in path order

	// of an invisible edge: it moves along, but nothing keeps clear of it
	hidden bool
	corner bool // a run at the end of an edge in the column of a corner
	marker bool // the cell of an arrowhead before a box, see addEdges
}

// meets reports whether a ends across where b starts, or b where a starts
func (a rigid) meets(b rigid) bool { return a.c1 == b.c0 || b.c1 == a.c0 }

// apart reports whether a and b share no cell across
func (a rigid) apart(b rigid) bool { return a.c0 > b.c1 || b.c0 > a.c1 }

// spans reports whether a covers row across
func (a rigid) spans(row int) bool { return a.rows().has(row) }

// rows returns the rows a covers across
func (a rigid) rows() rowSpan { return rowSpan{a.c0, a.c1} }

// nextRun reports whether a and b are runs of one edge, one after the other
func (a rigid) nextRun(b rigid) bool {
	return a.kind == runKind && b.kind == runKind && a.index == b.index && (a.group-b.group == 1 || b.group-a.group == 1)
}

type rigidKind uint8

const (
	nodeKind rigidKind = iota
	runKind
	labelKind
	borderKind // a side of a cluster
)

// labelRef is a label of an edge (which of mainLabel, headLabel and
// tailLabel) beside the run of anchor: side beforeRun or afterRun it,
// dist cells off; withRun along it, moving with it. With side alongRun
// it is along the elastic run from anchor to end, its middle dist cells
// past the start and endDist before the end. at is the cell text
// measures it from.
type labelRef struct{ edge, which, item, anchor, end, side, dist, endDist, at, obj int }

// the labels of an edge, see labelRef
const (
	mainLabel = iota
	headLabel
	tailLabel
)

// where a label lies from its run, see labelRef
const (
	beforeRun = -1
	withRun   = 0
	afterRun  = 1
	alongRun  = 2
)

// passAxis is how compaction passes along one axis: along x, or along y
// with flip, where the layout is transposed and cell swapped so that the
// pass is along x
type passAxis struct {
	cell Vector
	grid compactGrid
	tie  rankHold
	flip bool // l is transposed
	// span is how many cells wide each cluster stays at least
	span []int
	// edges that share an end or a run with another, see crowded
	crowded []bool
}

// within calls f with l transposed when the axis is y
func (axis passAxis) within(l *Layout, f func()) {
	if axis.flip {
		transposeLayout(l)
		defer transposeLayout(l)
	}
	f()
}

// compactPass compacts a layout along x
type compactPass struct {
	passAxis
	l *Layout

	objs   []rigid
	parent []int // items, joined by union
	varOf  []int // the variable of every item, see variables
	// the item of every point of every edge path, see addEdges
	pointItem [][]int
	lastGroup []int // the last run of every edge
	labels    []labelRef
	sides     [][2]int // the objects of the sides of every cluster
	// jogs are where a run splits in two, at the point of a path that
	// starts the second half: true when that half stays at or before the
	// first, see jogAxis; jogGroup are the runs that start them, by the
	// edge and the group
	jogs     map[edgeAt]bool
	jogGroup map[edgeAt]bool
	// the rows of what the two sides of every constraint hold, see
	// critical
	rows [][2]rowSpan
}

// edgeAt is a point or a run of an edge, by its index
type edgeAt struct{ edge, at int }

// rowSpan are the rows c0 to c1
type rowSpan struct{ c0, c1 int }

// noRows holds no rows
var noRows = rowSpan{math.MaxInt, math.MinInt}

// oneRow returns the span of row r alone
func oneRow(r int) rowSpan { return rowSpan{r, r} }

// has reports whether s holds row
func (s rowSpan) has(row int) bool { return s.c0 <= row && row <= s.c1 }

// empty reports whether s holds no rows
func (s rowSpan) empty() bool { return s.c0 > s.c1 }

// rankHold is how the nodes of the ranks hold along an axis as compaction
// moves them, see compactAxis
type rankHold uint8

const (
	rankFree  rankHold = iota // across the ranks
	rankOrder                 // each edge keeps its head past its tail, see Options.Ranks
	rankTie                   // the nodes of a rank stay in line
)

// compactAxis pushes the objects of l together along x, with the nodes
// of the ranks held as axis.tie says (ranks are columns), and reports
// whether anything moved; l is transposed when axis.flip is set. A
// cluster i stays at least axis.span[i] cells wide.
func compactAxis(l *Layout, axis passAxis, jogs map[edgeAt]bool) bool {
	p, n, cons, lower, reach := newPass(l, axis, jogs)
	d := leastSolution(n, cons, lower)
	d = shortenRuns(n, cons, lower, reach, d)
	return p.apply(d)
}

// newPass returns a pass along x, its variables, their constraints and
// how far they reach, see compactAxis
func newPass(l *Layout, axis passAxis, jogs map[edgeAt]bool) (p *compactPass, n int, cons []constraint, lower, reach []int) {
	p = &compactPass{passAxis: axis, l: l, jogs: jogs, jogGroup: map[edgeAt]bool{}}
	p.addNodes(axis.tie == rankTie)
	p.addEdges()
	p.addClusters()
	n = p.variables()
	cons = p.constraints()

	// nothing moves past where the drawing starts, with the margin of a
	// cell that text leaves, and past 0, see compact
	start := math.MaxInt
	for _, o := range p.objs {
		start = min(start, o.lo)
	}
	start = max(min(start, axis.grid.lineSpace), 1)
	lower, reach = make([]int, n), make([]int, n)
	for i := range lower {
		lower[i] = math.MinInt32
		reach[i] = math.MinInt32
	}
	for _, o := range p.objs {
		v := p.varOf[o.item]
		lower[v] = max(lower[v], start-o.lo)
		reach[v] = max(reach[v], o.hi)
	}
	return p, n, cons, lower, reach
}

// jogAxis splits the runs that hold the width of l along x, see
// critical, compacts with jogs there, and reports whether it split any
func jogAxis(l *Layout, axis passAxis, beside bool) bool {
	p, n, cons, lower, reach := newPass(l, axis, nil)
	splits := p.critical(cons, leastSolution(n, cons, lower), lower, reach, beside)
	if len(splits) == 0 {
		return false
	}
	slices.SortFunc(splits, func(a, b jogSplit) int { return cmp.Or(a.edge-b.edge, a.at-b.at) })
	jogs := map[edgeAt]bool{}
	shift := map[int]int{}
	for _, s := range splits {
		path := l.Edges[s.edge].Path
		at := s.at + shift[s.edge]
		pt := Vector{X: path[at].X, Y: Length(s.row) * axis.cell.Y}
		l.Edges[s.edge].Path = slices.Insert(path, at+1, pt, pt)
		jogs[edgeAt{s.edge, at + 2}] = s.afterLeft
		shift[s.edge] += 2
	}

	compactAxis(l, axis, jogs)
	return true
}

// jogSplit splits the run of edge between its points at and at+1 in row,
// see jogAxis
type jogSplit struct {
	edge, at, row int
	afterLeft     bool
}

// critical returns where to split the runs that hold the width of the
// least solution d. What is joined moves as one, as a column of nodes
// and the straight runs between them; split at a row of one of its runs,
// it can come apart when what holds it from before lies on one side of
// that row and what it holds after on the other, at least a row off. The
// half that holds what comes after can then move before the other.
func (p *compactPass) critical(cons []constraint, d, lower, reach []int, beside bool) []jogSplit {
	n := len(d)
	width := math.MinInt
	for v := range n {
		width = max(width, d[v]+reach[v])
	}

	// the constraints that pull a label along with its run, see
	// constraints, hold no rows: what holds the label holds the run too
	tight := func(k int) bool {
		c := cons[k]
		return d[c.b] == d[c.a]+c.min && !p.rows[k][0].empty()
	}
	in := make([][]int, n)
	for k, c := range cons {
		if tight(k) {
			in[c.b] = append(in[c.b], k)
		}
	}

	// the variables on a tight path to the far end
	crit := make([]bool, n)
	var queue []int
	for v := range n {
		if d[v]+reach[v] == width {
			crit[v] = true
			queue = append(queue, v)
		}
	}

	for len(queue) > 0 {
		v := queue[0]
		queue = queue[1:]
		for _, k := range in[v] {
			if a := cons[k].a; !crit[a] {
				crit[a] = true
				queue = append(queue, a)
			}
		}
	}

	out := make([][]int, n)
	for k, c := range cons {
		if tight(k) && crit[c.b] {
			out[c.a] = append(out[c.a], k)
		}
	}
	runs := make([][]int, n)
	for i, o := range p.objs {
		if v := p.varOf[o.item]; crit[v] && o.kind == runKind && o.group >= 0 && o.c1-o.c0 > 1 {
			runs[v] = append(runs[v], i)
		}
	}
	space := p.grid.lineSpace

	// side returns 1 when what constraint k holds of v, own, lies below
	// row and -1 when above; by the rows of the other side, other, when
	// own lies across row; 0 when that lies around row too
	side := func(own, other rowSpan, row int) int {
		across := own.has(row)
		switch {
		case own.c1 < row || across && other.c1+space < row:
			return -1
		case own.c0 > row || across && other.c0-space > row:
			return 1
		}

		return 0
	}

	// oneSide returns the side of row that the constraints ks all hold
	// v on, by the rows of their own side own, 2 when there is none
	oneSide := func(ks []int, own, row int) int {
		s := 0
		for _, k := range ks {
			t := side(p.rows[k][own], p.rows[k][1-own], row)
			if t == 0 || s != 0 && t != s {
				return 2
			}
			s = t
		}
		return s
	}

	var splits []jogSplit
	for v := range n {
		if len(runs[v]) == 0 || len(in[v]) == 0 || len(out[v]) == 0 || d[v] == lower[v] || d[v]+reach[v] == width {
			continue
		}
	runs:
		for _, r := range runs[v] {
			o := p.objs[r]
			if !p.l.Edges[o.index].Merged.IsZero() {
				continue
			}

			// every row against every constraint, which a sweep over their
			// rows would cut on tall graphs
			top, bottom := p.endRoom(o)
			// a row beside a label of the edge only with beside, or when
			// there is no other: the label goes with the half nearest to
			// it, which can be the wrong one there
			fallback, found := jogSplit{}, false
			for row := o.c1 - bottom; row >= o.c0+top; row-- {
				// what holds v from before on one side, what v holds on the
				// other
				ins, outs := oneSide(in[v], 1, row), oneSide(out[v], 0, row)
				if ins == 2 || outs == 2 || ins == outs {
					continue
				}
				split, ok := p.split(o, row, outs > 0)
				switch {
				case ok && (beside || !p.labelled(o.index, row)):
					splits = append(splits, split)
					break runs
				case ok && !found:
					fallback, found = split, true
				}
			}
			if found {
				splits = append(splits, fallback)
				break
			}
		}
	}

	return splits
}

// labelled reports whether a label of edge e lies in row: it goes with
// the run nearest to it, which a jog there can make the wrong half
func (p *compactPass) labelled(e, row int) bool {
	for _, lb := range p.labels {
		if o := p.objs[lb.obj]; lb.edge == e && o.spans(row) {
			return true
		}
	}
	return false
}

// endRoom returns the rows a jog keeps from the top and the bottom end
// of run o: at a node, the cells the run keeps for a marker and past an
// outline, see constraints, and a row between it and a turn
func (p *compactPass) endRoom(o rigid) (top, bottom int) {
	space := p.grid.lineSpace
	top, bottom = 2*space, 2*space
	path := p.l.Edges[o.index].Path
	items := p.pointItem[o.index]
	edge := p.l.Graph.Edges[o.index]
	for _, end := range edgeEnds(edge, len(path)) {
		if items[end.at] != o.item {
			continue
		}
		keep := p.endKeep(end.node, end.marked)
		switch p.row(path[end.at].Y) {
		case o.c0:
			top = max(keep, space)
		case o.c1:
			bottom = max(keep, space)
		}
	}

	return top, bottom
}

// split returns where to split run o at row, so that the half below row
// moves before the other, or the half above when below is not set
func (p *compactPass) split(o rigid, row int, below bool) (jogSplit, bool) {
	path := p.l.Edges[o.index].Path
	items := p.pointItem[o.index]
	for i := 0; i+1 < len(path); i++ {
		r0, r1 := p.row(path[i].Y), p.row(path[i+1].Y)
		if items[i] != o.item || items[i+1] != o.item || p.col(path[i].X) != p.col(path[i+1].X) || row <= min(r0, r1) || row >= max(r0, r1) {
			continue
		}
		afterLeft := (r1 > row) == below
		// the jog goes the way the edge goes, or it would step back
		if from, to := p.col(path[0].X), p.col(path[len(path)-1].X); from != to && afterLeft != (to < from) {
			return jogSplit{}, false
		}
		return jogSplit{edge: o.index, at: i, row: row, afterLeft: afterLeft}, true
	}

	return jogSplit{}, false
}

// border returns the cell of the side of node that a run to the cell
// toward leaves from, or at when toward is not beside the node: the ends
// of paths can sit a cell inside the border, where text draws them
func (p *compactPass) border(node *Node, toward, at int) int {
	box := p.objs[p.l.nodeIndex[node]]
	switch {
	case p.grid.text && p.l.Nodes[p.l.nodeIndex[node]].Shape == PointShape:
		// a point is one cell, see addNodes, but the ends of its edges
		// stay where the layout put them, on the border of its box
		return at
	case toward > box.hi:
		return box.hi
	case toward < box.lo:
		return box.lo
	}

	return at
}

// col and row return the cell of a coordinate, as format/text rounds to
// cells, from 0, see compact
func (p *compactPass) col(v Length) int { return int(math.Floor(float64(v/p.cell.X) + 0.5)) }
func (p *compactPass) row(v Length) int { return int(math.Floor(float64(v/p.cell.Y) + 0.5)) }

// newItem returns a new item, which moves on its own until joined
func (p *compactPass) newItem() int {
	p.parent = append(p.parent, len(p.parent))
	return len(p.parent) - 1
}

func (p *compactPass) find(i int) int {
	if p.parent[i] != i {
		p.parent[i] = p.find(p.parent[i])
	}
	return p.parent[i]
}

// union joins the items a and b, which then move together
func (p *compactPass) union(a, b int) { p.parent[p.find(a)] = p.find(b) }

// addNodes adds the boxes of the nodes, as items 0 to n-1; with tie, the
// nodes of a rank move together
func (p *compactPass) addNodes(tie bool) {
	rank := map[Length]int{}
	for i, box := range p.l.Nodes {
		p.newItem()
		// text draws extra outlines in the cells of the first, see
		// format/text's nodeBox
		inset := Length(0)
		if p.grid.text {
			inset = outlines(&lnode{Node: *p.l.Graph.Nodes[i]})
		}
		o := rigid{
			item: i, kind: nodeKind, index: i,
			lo: p.col(box.Left() + inset), hi: p.col(box.Right() - inset),
			c0: p.row(box.Top() + inset), c1: p.row(box.Bottom() - inset),
		}
		if p.grid.text && box.Shape == PointShape {
			// text draws a point in one cell, however much room the layout
			// keeps around it
			o.lo, o.c0 = p.col(box.Center.X), p.row(box.Center.Y)
			o.hi, o.c1 = o.lo, o.c0
		}
		p.objs = append(p.objs, o)
		if tie {
			if j, ok := rank[box.Center.X]; ok {
				p.union(i, j)
			}
			rank[box.Center.X] = i
		}
	}
}

// addEdges adds the runs of the edges and their labels. Points along a
// run across the axis, or a sloped segment, share an item; a run along
// the axis is elastic between its ends.
func (p *compactPass) addEdges() {
	p.pointItem = make([][]int, len(p.l.Edges))
	p.lastGroup = make([]int, len(p.l.Edges))
	merged := map[[4]int]int{}
	for e, path := range p.l.Edges {
		if len(path.Path) == 0 {
			continue
		}
		edge := p.l.Graph.Edges[e]
		items := make([]int, len(path.Path))
		group := -1
		var groups []int // index into objs of each run
		pointGroup := make([]int, len(path.Path))
		for i, pt := range path.Path {
			c, r := p.col(pt.X), p.row(pt.Y)
			_, jog := p.jogs[edgeAt{e, i}]
			if i == 0 || p.alongAxis(pt, path.Path[i-1]) || jog {
				group++
				if jog {
					p.jogGroup[edgeAt{e, group}] = true
				}
				pointGroup[i] = group
				items[i] = p.newItem()
				groups = append(groups, len(p.objs))
				p.objs = append(p.objs, rigid{
					item: items[i], lo: c, hi: c, c0: r, c1: r,
					kind: runKind, index: e, group: group, hidden: edge.Invisible,
				})
				continue
			}
			pointGroup[i] = group
			items[i] = items[i-1]
			o := &p.objs[groups[group]]
			o.lo, o.hi, o.c0, o.c1 = min(o.lo, c), max(o.hi, c), min(o.c0, r), max(o.c1, r)
		}

		// the ends stay where they leave their nodes; a run that leaves
		// the top or bottom in the column of a corner must not line up
		// with the next, or text can't tell it from the corner
		for _, end := range edgeEnds(edge, len(items)) {
			node := p.l.nodeIndex[end.node]
			p.union(items[end.at], node)
			run := &p.objs[groups[pointGroup[end.at]]]
			box := p.objs[node]
			run.corner = run.c0 != run.c1 && (run.lo == box.lo || run.lo == box.hi)
			// a run along the side of its node, as from a field to a
			// port past it, text draws out of the side instead, straight
			// for two cells before it can turn: keep them
			if run.c0 != run.c1 && run.c0 >= box.c0 && run.c1 <= box.c1 {
				switch run.lo {
				case box.lo:
					run.lo -= 2 * p.grid.lineSpace
				case box.hi:
					run.hi += 2 * p.grid.lineSpace
				}
			}
		}

		// merged edges run together from their shared end to where they
		// turn apart, and stay together where their points meet
		for i, pt := range path.Path {
			for k, group := range []int{path.Merged.Start, path.Merged.End} {
				if group == 0 {
					continue
				}
				at := [4]int{k, group, p.col(pt.X), p.row(pt.Y)}
				if item, ok := merged[at]; ok {
					p.union(items[i], item)
				} else {
					merged[at] = items[i]
				}
			}
		}

		// an arrowhead at a box takes the cell before its border: a line
		// that ran through that cell would leave text no room for it but
		// on the border. A run across the axis covers it already.
		for _, end := range edgeEnds(edge, len(items)) {
			if !end.marked || len(items) < 2 || !p.outlined(end.node) {
				continue
			}
			at, next := path.Path[end.at], path.Path[end.next]
			if !p.alongAxis(at, next) {
				continue
			}
			c, r := p.col(next.X), p.row(at.Y)

			// the cell past the side the run leaves from, also when the
			// end is on that side already
			switch box := p.objs[p.l.nodeIndex[end.node]]; {
			case c > box.hi:
				c = box.hi + 1
			case c < box.lo:
				c = box.lo - 1
			default:
				continue
			}

			// not a group next to the runs of the edge, see need
			p.objs = append(p.objs, rigid{
				item: items[end.at], lo: c, hi: c, c0: r, c1: r,
				kind: runKind, index: e, group: -2, hidden: edge.Invisible, marker: true,
			})
		}

		p.pointItem[e] = items
		p.lastGroup[e] = group

		// in the order of mainLabel, headLabel and tailLabel
		for which, label := range path.Labels(edge) {
			if label.Text != "" {
				p.addLabel(e, which, label.Center, label.Size, items, func(i int) rigid { return p.objs[groups[pointGroup[i]]] })
			}
		}
	}
}

// addLabel adds a label of edge e: it stays beside the segment of the
// path nearest to it, on the same side and no further, but it may come
// closer; along an elastic run its middle stays over the run. run
// returns the run of a point of the path, whose items are items.
func (p *compactPass) addLabel(e, which int, center, size Vector, items []int, run func(i int) rigid) {
	path := p.l.Edges[e].Path
	o := rigid{item: p.newItem(), kind: labelKind, index: e, hidden: p.l.Graph.Edges[e].Invisible}

	// a head or tail label halfway between the rows of text takes the
	// one toward its end, as the row past it can be that of a line it is
	// beside; rows run along x when flipped
	tie := 0
	if which != mainLabel {
		end := path[0]
		if which == headLabel {
			end = path[len(path)-1]
		}
		y, endY, cell := center.Y, end.Y, p.cell.Y
		if p.flip {
			y, endY, cell = center.X, end.X, p.cell.X
		}
		if v := float64(y / cell); endY < y && math.Abs(v-math.Floor(v)-0.5) < 1e-6 {
			tie = -1
		}
	}

	// as format/text puts a label: from its left, and around its middle
	// row
	n := max(1, int(math.Round(float64(size.X/p.cell.X))))
	o.lo = p.col(center.X - size.X/2)
	if p.flip {
		o.lo = p.col(center.X) - (n-1)/2 + tie
	}
	o.hi = o.lo + n - 1
	n = max(1, int(math.Round(float64(size.Y/p.cell.Y))))
	o.c0 = p.row(center.Y) - (n-1)/2 + tie
	if p.flip {
		o.c0 = p.row(center.Y - size.Y/2)
	}
	o.c1 = o.c0 + n - 1

	best, bestDist := 0, math.MaxInt
	for i := range max(len(items)-1, 1) {
		a, b := path[i], path[min(i+1, len(items)-1)]
		lo, hi := min(p.col(a.X), p.col(b.X)), max(p.col(a.X), p.col(b.X))
		c0, c1 := min(p.row(a.Y), p.row(b.Y)), max(p.row(a.Y), p.row(b.Y))
		if d := max(lo-o.hi, o.lo-hi, 0) + max(c0-o.c1, o.c0-c1, 0); d < bestDist {
			best, bestDist = i, d
		}
	}

	ref := labelRef{edge: e, which: which, item: o.item, at: o.lo}
	if p.flip {
		ref.at = p.col(center.X) + tie
	}
	i, j := best, min(best+1, len(items)-1)
	ci, cj := p.col(path[i].X), p.col(path[j].X)
	if items[i] != items[j] && ci > cj {
		i, j, ci, cj = j, i, cj, ci
	}
	switch anchor := run(i); {
	case items[i] != items[j] && o.lo <= cj && o.hi >= ci && which != mainLabel:
		// a head or tail label along a run keeps its distance from the
		// end it labels, or it could slide to the other
		k := max(i, j)
		if which == tailLabel {
			k = min(i, j)
		}
		ref.anchor = items[k]
		p.union(o.item, items[k])
	case items[i] != items[j] && o.lo <= cj && o.hi >= ci:
		ref.side = alongRun
		ref.anchor = items[i]
		ref.end = items[j]
		ref.dist, ref.endDist = (o.lo+o.hi)/2-ci, cj-(o.lo+o.hi)/2
	case items[i] != items[j] && o.lo > cj:
		// past the end of an elastic run
		anchor = run(j)
		fallthrough
	default:
		ref.anchor = anchor.item
		switch {
		case o.hi < anchor.lo:
			ref.side, ref.dist = beforeRun, anchor.lo-o.hi
		case o.lo > anchor.hi:
			ref.side, ref.dist = afterRun, o.lo-anchor.hi
		default:
			p.union(o.item, anchor.item)
		}
	}

	ref.obj = len(p.objs)
	p.objs = append(p.objs, o)
	p.labels = append(p.labels, ref)
}

// addClusters adds the sides of the clusters, and along x their labels,
// which text writes over the top of the frame from the corner on, span
// cells: lines that cross the frame there would be cut
func (p *compactPass) addClusters() {
	span := p.span
	p.sides = make([][2]int, len(p.l.Clusters))
	for i, box := range p.l.Clusters {
		c0, c1 := p.row(box.TopLeft.Y), p.row(box.BottomRight.Y)
		x0, x1 := p.col(box.TopLeft.X), p.col(box.BottomRight.X)
		p.sides[i] = [2]int{len(p.objs), len(p.objs) + 1}
		left := p.newItem()
		p.objs = append(p.objs,
			rigid{item: left, lo: x0, hi: x0, c0: c0, c1: c1, kind: borderKind},
			rigid{item: p.newItem(), lo: x1, hi: x1, c0: c0, c1: c1, kind: borderKind})
		if p.grid.text && !p.flip && span[i] > 0 {
			p.objs = append(p.objs, rigid{item: left, lo: x0 + 1, hi: x0 + span[i] - 1, c0: c0, c1: c0, kind: labelKind, index: -1})
		}
	}
}

// variables numbers the joined items, and returns how many there are
func (p *compactPass) variables() int {
	vars := map[int]int{}
	p.varOf = make([]int, len(p.parent))
	for i := range p.parent {
		r := p.find(i)
		if _, ok := vars[r]; !ok {
			vars[r] = len(vars)
		}
		p.varOf[i] = vars[r]
	}

	return len(vars)
}

// own reports whether one of a and b is a node and the other, in rows
// past it, the run into the other end of an edge that leaves the node on
// the side toward the run: the edge turns once, off that side, and is
// kept off the node there, see constraints, so the run may pass the
// corner of the node in the next row
func (p *compactPass) own(a, b rigid) bool {
	if a.kind == runKind {
		a, b = b, a
	}
	if a.kind != nodeKind || b.kind != runKind {
		return false
	}
	edge := p.l.Graph.Edges[b.index]
	path := p.l.Edges[b.index].Path
	side := a.c1
	if b.c1 < a.c0 {
		side = a.c0
	}
	node := p.l.Graph.Nodes[a.index]
	if p.lastGroup[b.index] != 1 {
		return false
	}

	// on the side, not on a corner, and with the cells the other end
	// keeps for its marker and its border, see constraints, across: else
	// text may have drawn the end on the border, and has no room left
	on := func(pt Vector, far *Node, marked bool) bool {
		keep := p.endKeep(far, marked)
		return p.row(pt.Y) == side && a.lo < p.col(pt.X) && p.col(pt.X) < a.hi && b.c1-b.c0 >= keep
	}

	return edge.From == node && b.group == 1 && on(path[0], edge.To, edge.HeadMarker().Drawn()) ||
		edge.To == node && b.group == 0 && on(path[len(path)-1], edge.From, edge.ArrowTail.Drawn())
}

// outlined reports whether text draws an outline around node
func (p *compactPass) outlined(node *Node) bool {
	return p.l.Nodes[p.l.nodeIndex[node]].Shape != None
}

// endKeep returns the cells a run keeps at its end at node: one for a
// marker there, and one more past the outline of the node
func (p *compactPass) endKeep(node *Node, marked bool) int {
	keep := 0
	if marked {
		keep += p.grid.lineSpace
	}
	if p.outlined(node) {
		keep += p.grid.lineSpace
	}
	return keep
}

// alongAxis reports whether a and b are in one row and different
// columns
func (p *compactPass) alongAxis(a, b Vector) bool {
	return p.row(a.Y) == p.row(b.Y) && p.col(a.X) != p.col(b.X)
}

// plain reports whether o is a node without outline, which text draws
// in a frame of blank cells where edges end, see draw.PlainBox
func (p *compactPass) plain(o rigid) bool {
	return o.kind == nodeKind && p.l.Nodes[o.index].Shape == None
}

// need returns the cells from the end of a to the start of b: space, but
// lines may run side by side, and beside nodes and their own labels.
// Two runs of an edge that meet only at the run
// between them may line up, which straightens the edge.
func (p *compactPass) need(a, b rigid) int {
	if a.kind > b.kind {
		a, b = b, a
	}
	switch {
	case a.marker || b.marker:
		// a marker only keeps its own cell
		return p.grid.lineSpace
	case a.kind == runKind && b.kind == runKind:
		if a.nextRun(b) && a.meets(b) && !a.corner && !b.corner {
			return 0
		}
		if min(a.c1, b.c1) <= max(a.c0, b.c0) {
			// they don't run alongside, but meet at most at a row, as
			// where one turns into a node beside another's end
			return p.grid.lineSpace
		}
		return p.grid.trackSpace
	case a.kind == nodeKind && b.kind == runKind:
		// a line keeps twice the room from the nodes it passes
		if node, edge := p.l.Graph.Nodes[a.index], p.l.Graph.Edges[b.index]; edge.From != node && edge.To != node {
			return 2 * p.grid.lineSpace
		}
		return p.grid.lineSpace
	case a.kind == runKind && b.kind == labelKind && a.index == b.index:
		return p.grid.lineSpace
	}

	return p.grid.space
}

// constraints returns the constraints on how far the variables move
func (p *compactPass) constraints() (cons []constraint) {
	span := p.span
	objs := p.objs
	varOf := p.varOf
	grid := p.grid

	// the constraints added since hold rows a and b
	mark := func(a, b rowSpan) {
		for len(p.rows) < len(cons) {
			p.rows = append(p.rows, [2]rowSpan{a, b})
		}
	}
	cons, spans := p.separations()
	p.rows = append(p.rows, spans...)

	// a run along the axis doesn't turn around; one that ends at a node
	// keeps a cell for each arrowhead or other marker at its ends, and
	// from a node with an outline a cell more past its border: a bend
	// next to the border, or the line between two boxes, which text
	// would otherwise draw as a bare arrowhead between borders
	for e, items := range p.pointItem {
		path := p.l.Edges[e].Path
		edge := p.l.Graph.Edges[e]
		for i := 1; i < len(items); i++ {
			va, vb := varOf[items[i-1]], varOf[items[i]]
			if va == vb {
				continue
			}
			if after, ok := p.jogs[edgeAt{e, i}]; ok {
				// a jog turns the way it narrows, see jogAxis
				if after {
					va, vb = vb, va
				}
				cons = append(cons, constraint{va, vb, 0, true})
				r := p.row(path[i].Y)
				mark(oneRow(r), oneRow(r))
				continue
			}
			ca, cb := p.col(path[i-1].X), p.col(path[i].X)
			a, b := ca, cb
			// (a node without outline takes its marker in its blank frame)
			keep := 0
			end := func(node *Node, marked bool, at *int, toward int) {
				keep += p.endKeep(node, marked)
				if p.outlined(node) {
					*at = p.border(node, toward, *at)
				}
			}
			if i == len(items)-1 {
				end(edge.To, edge.HeadMarker().Drawn(), &b, ca)
			}
			if i == 1 {
				end(edge.From, edge.ArrowTail.Drawn(), &a, cb)
			}
			if a > b {
				a, b, va, vb = b, a, vb, va
			}
			cons = append(cons, constraint{va, vb, min(keep, b-a) - (b - a), true})
			r := p.row(path[i].Y)
			mark(oneRow(r), oneRow(r))
		}
	}

	// a label beside its run comes closer to it, but not up to it, as
	// the runs it shares no row with don't keep it off; shortenRuns pulls
	// it in as it does the runs of edges
	for _, lb := range p.labels {
		label := varOf[lb.item]
		anchor := varOf[lb.anchor]
		o := objs[lb.obj]
		rows := o.rows()
		switch lb.side {
		case beforeRun:
			cons = append(cons, constraint{anchor, label, 0, false})
			mark(noRows, noRows) // keeps the label from falling behind
			cons = append(cons, constraint{label, anchor, min(grid.lineSpace, lb.dist) - lb.dist, true})
		case afterRun:
			cons = append(cons, constraint{label, anchor, 0, false})
			mark(noRows, noRows)
			cons = append(cons, constraint{anchor, label, min(grid.lineSpace, lb.dist) - lb.dist, true})
		case alongRun:
			end := varOf[lb.end]
			cons = append(cons, constraint{anchor, label, min(0, lb.dist) - lb.dist, false}, constraint{label, end, min(0, lb.endDist) - lb.endDist, false})
		}

		mark(rows, rows)
	}

	for i, s := range p.sides {
		a, b := objs[s[0]], objs[s[1]]
		dist := b.lo - a.hi
		cons = append(cons, constraint{varOf[a.item], varOf[b.item], min(span[i], dist) - dist, false})
		mark(a.rows(), b.rows())
		if p.flip && !grid.text {
			// Keep both members and nested frames below the label strip.
			below := func(i int, o rigid) {
				top := objs[p.sides[i][0]]
				gap := o.lo - top.hi
				cons = append(cons, constraint{varOf[top.item], varOf[o.item], min(span[i], gap) - gap, false})
				mark(top.rows(), o.rows())
			}
			cluster := p.l.Graph.Clusters[i]
			if cluster.Label != "" {
				for _, node := range cluster.Nodes {
					below(i, objs[p.l.nodeIndex[node]])
				}
			}
			if parent := cluster.Parent; parent != nil && parent.Label != "" {
				below(p.l.clusterIndex[parent], a)
			}
		}
	}

	// an edge keeps its head past its tail, or level with it on one rank,
	// as ranks in line would keep it, see Options.Ranks; an edge drawn
	// back stays free. Nodes are items 0 to n-1.
	if p.tie == rankOrder {
		back := p.l.Graph.RankDir == RightToLeft || p.l.Graph.RankDir == BottomToTop
		index := indexOf(p.l.Graph.Nodes)
		for _, edge := range p.l.Graph.Edges {
			a, b := index[edge.From], index[edge.To]
			if back {
				a, b = b, a
			}
			ca, cb := p.col(p.l.Nodes[a].Center.X), p.col(p.l.Nodes[b].Center.X)
			if ca > cb || varOf[a] == varOf[b] {
				continue
			}
			cons = append(cons, constraint{varOf[a], varOf[b], min(1, cb-ca) - (cb - ca), false})
			mark(objs[a].rows(), objs[b].rows())
		}
	}

	return cons
}

// separations returns the constraints that keep objects apart. Every two
// objects that share a row, or come within lineSpace of it, keep their
// order and the cells they need, or as many as they have when fewer:
// what overlaps already gets no closer. The rows around count too, as the
// pass across can stretch the runs that join objects into rows they
// don't share now: such runs keep apart as the objects at their ends do.
//
// Most of those pairs follow from others, and network simplex spends its
// time on how many constraints it gets. In a row, the objects between a
// and c keep each the next apart, and with it a from c by the gaps
// between them and their widths: when that is as much as a and c need,
// their own constraint is left out, which keeps the same solutions. So
// every object looks back along each of its rows only until the objects
// between keep anything further back apart from it.
func (p *compactPass) separations() ([]constraint, [][2]rowSpan) {
	objs := p.objs
	varOf := p.varOf
	grid := p.grid

	// the most cells two objects need, see need
	most := max(grid.space, 2*grid.lineSpace, grid.trackSpace) + grid.lineSpace

	// objects in the order their pairs are oriented: by middle, then index
	byMiddle := make([]int, len(objs))
	for i := range byMiddle {
		byMiddle[i] = i
	}
	slices.SortFunc(byMiddle, func(a, b int) int {
		return cmp.Or(objs[a].lo+objs[a].hi-objs[b].lo-objs[b].hi, a-b)
	})

	// Any two objects in one of the rows near pair, as each covers its
	// rows and lineSpace more below them. A marker keeps only its own
	// cell, so it pairs only with what is in its row, in along.
	var others, markerRows []int // where the rows start
	for _, o := range objs {
		switch {
		case o.hidden:
		case o.marker:
			markerRows = append(markerRows, o.c0)
		default:
			others = append(others, o.c0, o.c1+grid.lineSpace+1)
		}
	}

	slices.Sort(others)
	others = slices.Compact(others)
	slices.Sort(markerRows)
	markerRows = slices.Compact(markerRows)
	near := p.rowsOf(byMiddle, others, func(o rigid) (int, int, bool) {
		return o.c0, o.c1 + grid.lineSpace, !o.hidden && !o.marker
	}, p.gap)
	along := p.rowsOf(byMiddle, markerRows, func(o rigid) (int, int, bool) {
		return o.c0, o.c1, !o.hidden
	}, p.gap)

	// pairs go in order of the first row of one object and then of the
	// other, as network simplex breaks ties by the order it gets them in
	pos := make([]int, len(objs))
	for i := range pos {
		pos[i] = i
	}
	slices.SortFunc(pos, func(a, b int) int { return objs[a].c0 - objs[b].c0 })
	for x, i := range slices.Clone(pos) {
		pos[i] = x
	}
	type pair struct {
		key  uint64
		c    constraint
		rows [2]rowSpan // of the objects the constraint keeps apart
	}
	var pairs []pair
	seen := make([]int, len(objs)) // the object a candidate was found for, +1
	implied := make([]bool, len(objs))
	var found []int
	for c, o := range objs {
		if o.hidden {
			continue
		}
		found = found[:0]
		walk := func(rs *rowSet, markersOnly bool) {
			for r := rs.first[c]; r <= rs.last[c]; r++ {
				row, q, qmax := rs.row(r)
				pc := rs.at[rs.atStart[c]+r-rs.first[c]]
				for i := pc - 1; i >= 0; i-- {
					// what is further back is kept apart by what is between
					if i < pc-1 && q[pc]-qmax[i]-(o.hi-o.lo) >= most {
						break
					}
					a := row[i]
					if markersOnly && !o.marker && !objs[a].marker || varOf[objs[a].item] == varOf[o.item] {
						continue
					}
					if seen[a] != c+1 {
						seen[a] = c + 1
						implied[a] = false
						found = append(found, a)
					}
					if i < pc-1 && !implied[a] && q[pc]-q[i]-(o.hi-o.lo) >= p.gap(a, c) {
						implied[a] = true
					}
				}
			}
		}
		walk(near, false)
		walk(along, true)
		for _, a := range found {
			if !implied[a] && p.gap(a, c) != freeGap {
				x, y := pos[a], pos[c]
				key := uint64(min(x, y))<<32 | uint64(max(x, y))
				con := constraint{varOf[objs[a].item], varOf[o.item], p.gap(a, c) - (o.lo - objs[a].hi), false}
				rows := [2]rowSpan{objs[a].rows(), o.rows()}
				pairs = append(pairs, pair{key, con, rows})
			}
		}
	}

	slices.SortFunc(pairs, func(a, b pair) int { return cmp.Compare(a.key, b.key) })
	cons := make([]constraint, len(pairs))
	spans := make([][2]rowSpan, len(pairs))
	for i, pr := range pairs {
		cons[i] = pr.c
		spans[i] = pr.rows
	}
	return cons, spans
}

// freeGap is a gap that keeps nothing apart, low enough that no sum of
// gaps through it implies a pair is kept apart, see separations
const freeGap = -1 << 40

// gap returns the cells that the objects i and j, i first, keep between
// them: as many as they have when they move together, and freeGap for a
// node and the run of an edge past its corner, see own, which nothing
// implied through them may count on either
func (p *compactPass) gap(i, j int) int {
	a, b := p.objs[i], p.objs[j]
	dist := b.lo - a.hi
	if p.varOf[a.item] == p.varOf[b.item] {
		return dist
	}
	if a.apart(b) && p.own(a, b) {
		return freeGap
	}
	// the label on top of a cluster's frame only touches the side of a
	// frame ending in the row above it: stacked frames move along each
	// other freely
	clusterLabel := func(o rigid) bool { return o.kind == labelKind && o.index < 0 }
	if (a.kind == borderKind && clusterLabel(b) || b.kind == borderKind && clusterLabel(a)) && (a.c1 < b.c0 || b.c1 < a.c0) {
		return freeGap
	}

	// the halves of a run split by a jog, see jogAxis
	if a.nextRun(b) && p.jogGroup[edgeAt{a.index, max(a.group, b.group)}] {
		return freeGap
	}
	if p.grid.text && p.plain(a) && p.plain(b) {
		// the blank frames of nodes without outline keep their texts
		// apart already, and may share a cell: the boxes touch, as sharp
		// as their sides lie, but don't overlap
		over := p.l.Nodes[a.index].Right() - p.l.Nodes[b.index].Left()
		return dist + min(int(math.Ceil(float64(over/p.cell.X)-1e-6)), 0)
	}
	need := p.need(a, b)
	crowded := func(o rigid) bool { return o.kind == runKind && p.crowded[o.index] }
	if !a.marker && !b.marker && (crowded(a) || crowded(b)) {
		need += p.grid.lineSpace // room to draw them apart, see crowded
	}
	return min(need, dist)
}

// rowSet is the objects in a set of rows, each row in the order of
// byMiddle, see separations, with the gaps that keep them apart
type rowSet struct {
	start []int // where every row starts in objs, q and qmax
	objs  []int
	// q[k] is the cells from the start of the first object of its row to
	// the end of the k-th, as the gaps between them keep them; qmax[k]
	// the most of q from the start of the row to k
	q, qmax     []int
	first, last []int // the rows of every object, last < first if none
	atStart     []int // where the rows of every object start in at
	at          []int // where an object is in each of its rows
}

func (rs *rowSet) row(r int) (objs, q, qmax []int) {
	a, b := rs.start[r], rs.start[r+1]
	return rs.objs[a:b], rs.q[a:b], rs.qmax[a:b]
}

// rowsOf returns the objects in the rows that start at starts, which end
// where the next starts; span returns the rows an object covers, which
// start and end with rows of starts, and whether it is in any
func (p *compactPass) rowsOf(byMiddle, starts []int, span func(rigid) (lo, hi int, ok bool), gap func(i, j int) int) *rowSet {
	n := len(p.objs)
	rs := &rowSet{start: make([]int, len(starts)+1), first: make([]int, n), last: make([]int, n), atStart: make([]int, n)}
	total := 0
	for i, o := range p.objs {
		rs.first[i], rs.last[i] = 0, -1
		if lo, hi, ok := span(o); ok {
			rs.first[i], _ = slices.BinarySearch(starts, lo)
			rs.last[i], _ = slices.BinarySearch(starts, hi+1)
			rs.last[i]--
		}
		rs.atStart[i] = total
		for r := rs.first[i]; r <= rs.last[i]; r++ {
			rs.start[r+1]++
			total++
		}
	}

	for r := range starts {
		rs.start[r+1] += rs.start[r]
	}
	rs.objs, rs.q, rs.qmax, rs.at = make([]int, total), make([]int, total), make([]int, total), make([]int, total)
	fill := slices.Clone(rs.start[:len(starts)])
	for _, i := range byMiddle {
		for r := rs.first[i]; r <= rs.last[i]; r++ {
			rs.at[rs.atStart[i]+r-rs.first[i]] = fill[r] - rs.start[r]
			rs.objs[fill[r]] = i
			fill[r]++
		}
	}

	for r := range starts {
		row, q, qmax := rs.row(r)
		for k, i := range row {
			q[k] = p.objs[i].hi - p.objs[i].lo
			qmax[k] = q[k]
			if k > 0 {
				q[k] += q[k-1] + gap(row[k-1], i)
				qmax[k] = max(qmax[k-1], q[k])
			}
		}
	}

	return rs
}

// apply moves everything by d cells, and reports whether anything moved
func (p *compactPass) apply(d []int) bool {
	l := p.l
	cell := p.cell
	moved := false
	shift := func(item int) Length {
		k := d[p.varOf[item]]
		moved = moved || k != 0
		return Length(k) * cell.X
	}

	// a point goes in the middle of its cell, as text draws it, and the
	// ends of its edges follow; snap is how far past its whole cells. A
	// box moves by whole cells, so that both its sides round as before.
	// A point in line with a box that it moves with, as in a rank, stays
	// in line with it.
	snap := make([]Length, len(l.Nodes))
	boxAt := map[[2]Length]bool{} // the var and center of every box
	for i, box := range l.Nodes {
		if box.Shape != PointShape {
			boxAt[[2]Length{Length(p.varOf[i]), box.Center.X}] = true
		}
	}
	for i := range l.Nodes {
		box := &l.Nodes[i]
		at := box.Center.X + shift(i)
		switch {
		case p.grid.text && box.Shape == PointShape && !boxAt[[2]Length{Length(p.varOf[i]), box.Center.X}]:
			box.Center.X = Length(p.objs[i].lo+d[p.varOf[i]]) * cell.X
		case p.grid.text && box.Shape == None:
			// the sides of the blank frame on cells, so that two frames
			// can share one without overlapping
			box.Center.X = Length(p.objs[i].lo+d[p.varOf[i]])*cell.X + box.Center.X - box.Left()
		default:
			box.Center.X = at // its sides round to the cells they did
		}

		snap[i] = box.Center.X - at
	}

	// a run across the axis goes to the middle of its cell, where text
	// draws it: off the middle, runs in neighboring cells can be a hair
	// apart, which reads as overlapping where the diagnostics measure.
	// The end of a run along it stays on the side of its node, and so
	// does a run at the end that lies on that side, as from a field of a
	// record: in the middle of the cell it would run inside the node.
	onSide := func(node *Node, x Length) bool {
		i := l.nodeIndex[node]
		moved := shift(i) + snap[i]
		box := l.Nodes[i]
		return (x-(box.Left()-moved)).Abs() < 1e-3 || (x-(box.Right()-moved)).Abs() < 1e-3
	}

	for e, items := range p.pointItem {
		path := l.Edges[e].Path
		edge := l.Graph.Edges[e]
		for i, item := range items {
			switch {
			case item == items[0] && onSide(edge.From, path[i].X):
				path[i].X += shift(item) + snap[l.nodeIndex[edge.From]]
			case item == items[len(items)-1] && onSide(edge.To, path[i].X):
				path[i].X += shift(item) + snap[l.nodeIndex[edge.To]]
			case i > 0 && items[i-1] == item || i+1 < len(items) && items[i+1] == item:
				path[i].X = Length(p.col(path[i].X)+d[p.varOf[item]]) * cell.X
			case i == 0:
				path[i].X += shift(item) + snap[l.nodeIndex[edge.From]]
			case i == len(items)-1:
				path[i].X += shift(item) + snap[l.nodeIndex[edge.To]]
			default:
				path[i].X += shift(item)
			}
		}
	}

	// labels go on the grid as text draws them, so that their boxes keep
	// off the lines in neighboring cells where the diagnostics measure:
	// the left side just past where its first cell starts, or the middle
	// row centered on its cell
	for _, lb := range p.labels {
		at := &l.Edges[lb.edge]
		// by mainLabel, headLabel and tailLabel
		center := []*Vector{&at.LabelCenter, &at.HeadLabelCenter, &at.TailLabelCenter}[lb.which]
		size := []Vector{at.LabelSize, at.HeadLabelSize, at.TailLabelSize}[lb.which]
		k := lb.at + d[p.varOf[lb.item]]
		moved = moved || d[p.varOf[lb.item]] != 0
		if p.flip {
			center.X = Length(k) * cell.X
		} else {
			center.X = (Length(k)-0.49)*cell.X + size.X/2
		}
	}

	for i, s := range p.sides {
		l.Clusters[i].TopLeft.X += shift(p.objs[s[0]].item)
		l.Clusters[i].BottomRight.X += shift(p.objs[s[1]].item)
	}
	return moved
}
