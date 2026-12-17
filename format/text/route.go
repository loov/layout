package text

import (
	"container/heap"
	"iter"
	"math/bits"

	"github.com/loov/layout"
)

// route returns the cells of an edge, see edgeCells, along which it runs
// on no run of another edge drawn so far, see canvas.line: its own when
// they share none, or else the cheapest way around them, in steps and
// turns. Its ends can move along the sides of the boxes they are on,
// away from the ends of others. Lines still cross other edges, and
// merged edges, which are one, share runs. When there is no way around,
// the edge keeps its cells.
func (c *canvas) route(edge *layout.Edge, cells []point) []point {
	if len(cells) < 2 {
		return cells
	}
	id, merged := c.edgeOwner(edge)
	last := len(cells) - 1
	if c.clear(cells, id, merged) && c.onSide(cells[0], cells[1], edge.From) && c.onSide(cells[last], cells[last-1], edge.To) {
		return cells
	}
	starts := c.endCells(cells[0], cells[1], edge.From, edge.FromField, edge.FromPort)
	goals := c.endCells(cells[last], cells[last-1], edge.To, edge.ToField, edge.ToPort)
	if route := c.search(starts, goals, id); route != nil {
		return route
	}
	return cells
}

// numberEdges hands out the ids of the edges with paths to draw, in order,
// see edgeOwner
func (c *canvas) numberEdges(edges []*layout.Edge, paths [][]point) {
	c.own = map[*layout.Edge]edgeID{}
	for i, edge := range edges {
		if !edge.Invisible && len(paths[i]) >= 2 {
			c.ids++
			c.own[edge] = c.ids
		}
	}
}

// edgeOwner returns the id that edge draws with: that of its merged
// group, else its own, see numberEdges; and whether it is merged
func (c *canvas) edgeOwner(edge *layout.Edge) (edgeID, bool) {
	if id, ok := c.merged[edge]; ok {
		return id, true
	}
	return c.own[edge], false
}

// onSide reports whether end, heading to next along the edge, is where
// an edge can end on the box of node, see sideCells, or off the box, where
// it stays
func (c *canvas) onSide(end, next point, node *layout.Node) bool {
	if _, ok := c.boxes[node]; !ok || c.l.Node(node).Shape == layout.PointShape {
		return true
	}
	out := c.side(end, next, node)
	if out == 0 {
		return true // off the box
	}
	along, at := c.sideLine(node, out)
	lo, hi := c.sideCells(node, along)
	i := end.at(along)
	return end.at(1-along) == at && lo <= i && i <= hi
}

// sideLine returns the axis that side of the box of node runs along and
// the coordinate of the side on the other axis
func (c *canvas) sideLine(node *layout.Node, side uint8) (along, at int) {
	b := c.boxes[node]
	switch side {
	case down:
		return 0, b.Max.Y
	case left:
		return 1, b.Min.X
	case right:
		return 1, b.Max.X
	}
	return 0, b.Min.Y
}

// sideSpots yields the cells on side of the box of node where an edge can
// end, see sideCells, in order along the side
func (c *canvas) sideSpots(node *layout.Node, side uint8) iter.Seq[point] {
	return func(yield func(point) bool) {
		along, at := c.sideLine(node, side)
		lo, hi := c.sideCells(node, along)
		for i := lo; i <= hi; i++ {
			p := point{i, at}
			if along == 1 {
				p = point{at, i}
			}
			if !yield(p) {
				return
			}
		}
	}
}

// side returns the side of the box of node that end is on, heading to
// next along the edge: by where it is, or on a corner, or on a diamond
// of only a few rows, by where it heads; 0 off the box
func (c *canvas) side(end, next point, node *layout.Node) uint8 {
	b := c.boxes[node]
	if !b.contains(end) {
		return 0
	}
	inX, inY := b.insideX(end.X), b.insideY(end.Y)
	if c.l.Node(node).Shape != layout.Diamond {
		switch {
		case end.Y == b.Min.Y && inX:
			return up
		case end.Y == b.Max.Y && inX:
			return down
		case end.X == b.Min.X && inY:
			return left
		case end.X == b.Max.X && inY:
			return right
		}
	}
	switch d := next.sub(end); {
	case abs(d.X) >= abs(d.Y) && d.X > 0:
		return right
	case abs(d.X) >= abs(d.Y) && d.X < 0:
		return left
	case d.Y < 0:
		return up
	case d.Y > 0:
		return down
	}

	return 0
}

// endCell is a cell an edge can end at, with the direction from the box
// out of it, and the cost of ending there instead of where it was
type endCell struct {
	at   point
	out  uint8
	cost int
}

// endCells returns the cells on the sides of the box of node where an
// edge can end instead of at end, toward next along the edge, the side it
// is on first; only end itself for dots and fields
func (c *canvas) endCells(end, next point, node *layout.Node, field string, side layout.Compass) []endCell {
	_, ok := c.boxes[node]
	out := uint8(0)
	if ok {
		out = c.side(end, next, node)
	}
	if !ok || c.fixedEnd(node, field, side) || c.l.Node(node).Shape == layout.PointShape {
		var cells []endCell
		for _, dir := range []uint8{up, down, left, right} {
			if out == 0 || dir == out {
				cells = append(cells, endCell{end, dir, 0})
			}
		}
		return cells
	}

	// the cells of the side it is on, see side, then of the other sides,
	// which an end takes only when it can't leave the side it is on
	var cells []endCell
	for _, side := range []uint8{up, down, left, right} {
		cost := 0
		if out != 0 && side != out {
			cost = otherSideCost
		}
		for cell := range c.sideSpots(node, side) {
			d := cell.sub(end)
			cells = append(cells, endCell{cell, side, cost + endMoveCost*max(abs(d.X), abs(d.Y))})
		}
	}

	return cells
}

// clear reports whether an edge with id can run along cells, its ends at
// the first and last, without sharing a run, an arrowhead or a box;
// merged edges share their ends, and the arrowheads before them
func (c *canvas) clear(cells []point, id edgeID, merged bool) bool {
	ends := map[point]bool{cells[0]: true, cells[len(cells)-1]: true}
	if merged {
		all := pathCells(nil, cells)
		if len(all) >= 2 {
			ends[all[1]], ends[all[len(all)-2]] = true, true
		}
	}
	ok := true
	pathSteps(cells, func(from, to point, dir uint8) {
		ok = ok && c.passes(from, to, dir, id, ends[from], ends[to])
	})
	return ok
}

// steps calls step for every cell to cell step from a to b, along the
// row first, then the column, as edges are drawn, see canvas.drawStep
func steps(a, b point, step func(from, to point, dir uint8)) {
	for x := a.X; x != b.X; x += sign(b.X - x) {
		dir := uint8(right)
		if b.X < x {
			dir = left
		}
		step(point{x, a.Y}, point{x + dx(dir), a.Y}, dir)
	}

	for y := a.Y; y != b.Y; y += sign(b.Y - y) {
		dir := uint8(down)
		if b.Y < y {
			dir = up
		}
		step(point{b.X, y}, point{b.X, y + dy(dir)}, dir)
	}
}

// pathSteps calls step for every cell to cell step along path, see steps
func pathSteps(path []point, step func(from, to point, dir uint8)) {
	for i := 0; i+1 < len(path); i++ {
		steps(path[i], path[i+1], step)
	}
}

// pathCells appends the cells along path, from its first to its last, to
// cells; none when path takes no step
func pathCells(cells []point, path []point) []point {
	first := true
	pathSteps(path, func(from, to point, _ uint8) {
		if first {
			cells = append(cells, from)
			first = false
		}
		cells = append(cells, to)
	})
	return cells
}

// free reports whether an edge with id can draw the arm toward dir in
// the cell at p: one that no other edge draws nor ends at, see reserve,
// off boxes and arrowheads unless p ends the edge
func (c *canvas) free(p point, dir uint8, id edgeID, end bool) bool {
	q := c.at(p.X, p.Y)
	if q == nil {
		return false
	}
	if owner, ok := c.reserved[p]; ok && owner != id {
		return false
	}
	if q.solid {
		return end
	}
	return q.lines&dir == 0 || q.ownerOn(dir) == id
}

// passes reports whether an edge with id can draw the step from from to
// to toward dir, see free; fromEnd and toEnd tell whether the cells end
// the edge
func (c *canvas) passes(from, to point, dir uint8, id edgeID, fromEnd, toEnd bool) bool {
	return c.free(from, dir, id, fromEnd) && c.free(to, opposite(dir), id, toEnd)
}

// crosses reports whether a line of an edge with id that enters the
// cell at p toward dir crosses the line of another edge there
func (c *canvas) crosses(p point, dir uint8, id edgeID) bool {
	q := c.at(p.X, p.Y)
	if q == nil || q.solid {
		return false
	}
	across := []uint8{left, right}
	if dir == left || dir == right {
		across = []uint8{up, down}
	}
	for _, d := range across {
		if q.lines&d != 0 && q.ownerOn(d) != id {
			return true
		}
	}
	return false
}

// the costs of search, in steps
const (
	// a turn
	turnCost = 4
	// crossing the cell of another edge's marker, see markCell
	markerCost = 8
	// crossing the line of another edge
	crossingCost = 8
	// ending on another side of a box than the one the end is on, see
	// endCells
	otherSideCost = 50
	// every cell an end moves along a side
	endMoveCost = 2
)

// search returns the cheapest cells from one of starts to one of goals,
// as corners, for an edge with id to run along without sharing a run, see
// route, or nil when there is no way
func (c *canvas) search(starts, goals []endCell, id edgeID) []point {
	if len(c.rows) == 0 {
		return nil
	}
	w, h := len(c.rows[0]), len(c.rows)
	dirs := []uint8{up, down, left, right}
	state := func(p point, d int) int { return (p.Y*w+p.X)*4 + d }
	cost := map[int]int{}
	prev := map[int]int{}
	goal := map[point]endCell{}
	for _, g := range goals {
		goal[g.at] = g
	}
	var queue costQueue
	for _, s := range starts {
		d := bits.TrailingZeros8(s.out)
		k := state(s.at, d)
		if old, ok := cost[k]; !ok || s.cost < old {
			cost[k] = s.cost
			prev[k] = -1
			heap.Push(&queue, costItem{k, s.cost})
		}
	}

	end := -1
	for queue.Len() > 0 {
		item := heap.Pop(&queue).(costItem)
		if item.cost > cost[item.state] {
			continue
		}
		k, d := item.state/4, item.state%4
		p := point{k % w, k / w}
		if _, ok := goal[p]; ok && prev[item.state] >= 0 {
			end = item.state
			break
		}
		start := prev[item.state] < 0
		// a straight cell past the start and before the goal, where the
		// markers of the ends go, see marker
		second := !start && prev[prev[item.state]] < 0
		for nd, dir := range dirs {
			if dir == opposite(dirs[d]) || (start || second) && nd != d {
				continue
			}
			to := p.step(dir)
			if to.X < 0 || to.Y < 0 || to.X >= w || to.Y >= h {
				continue
			}
			g, isGoal := goal[to]
			isGoal = isGoal && dir == opposite(g.out) && nd == d && !start
			if !c.passes(p, to, dir, id, start, isGoal) {
				continue
			}
			next := item.cost + 1
			if nd != d {
				next += turnCost
			}
			if c.marked(to, id) {
				next += markerCost
			}
			if c.crosses(to, dir, id) {
				next += crossingCost
			}
			if isGoal {
				next += g.cost
			}
			nk := state(to, nd)
			if old, ok := cost[nk]; ok && old <= next {
				continue
			}
			cost[nk] = next
			prev[nk] = item.state
			heap.Push(&queue, costItem{nk, next})
		}
	}

	if end < 0 {
		return nil
	}
	var cells []point
	for k := end; k >= 0; k = prev[k] {
		cell := k / 4
		cells = append(cells, point{cell % w, cell / w})
	}

	// back to front, keeping only the corners
	var corners []point
	for i := len(cells) - 1; i >= 0; i-- {
		if n := len(corners); n >= 2 {
			a, b := corners[n-2], corners[n-1]
			if inLine(a, b, cells[i]) {
				corners[n-1] = cells[i]
				continue
			}
		}
		corners = append(corners, cells[i])
	}

	return corners
}

type costItem struct{ state, cost int }

// costQueue is a heap of search states by cost
type costQueue []costItem

func (q costQueue) Len() int           { return len(q) }
func (q costQueue) Less(i, j int) bool { return q[i].cost < q[j].cost }
func (q costQueue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *costQueue) Push(x any)        { *q = append(*q, x.(costItem)) }
func (q *costQueue) Pop() any {
	old := *q
	item := old[len(old)-1]
	*q = old[:len(old)-1]
	return item
}

// reserve keeps the cells where edges end at fields, which they can't
// move off, and the two cells out from them, for them, see edgeID, so
// that the edges drawn before them keep off. Edges that end at one such
// cell draw as one, merged. It marks the cells of other markers too, see
// markCell.
func (c *canvas) reserve(edges []*layout.Edge, paths [][]point) {
	c.reserved = map[point]edgeID{}
	c.markers = map[point]edgeID{}
	by := map[point]*layout.Edge{}
	for i, edge := range edges {
		if edge.Invisible || len(paths[i]) < 2 {
			continue
		}
		path := paths[i]
		last := len(paths[i]) - 1
		ends := []bool{c.fixedEnd(edge.From, edge.FromField, edge.FromPort), c.fixedEnd(edge.To, edge.ToField, edge.ToPort)}
		markers := []bool{edge.ArrowTail.Drawn(), edge.HeadMarker().Drawn()}
		for k, end := range []point{path[0], path[last]} {
			next := path[1]
			node := edge.From
			if k == 1 {
				next = path[last-1]
				node = edge.To
			}
			own, _ := c.edgeOwner(edge)
			if !ends[k] {
				c.markCell(end, next, node, own, markers[k])
				continue
			}
			if other, ok := c.reserved[end]; ok && other != own {
				c.merged[by[end]], c.merged[edge] = other, other
				continue
			}
			c.reserved[end] = own
			by[end] = edge
			// and the two cells out from it, where its line leaves straight
			// and a marker goes, see search
			if out := c.side(end, next, node); out != 0 {
				cell := end
				for range 2 {
					cell = cell.step(out)
					if _, ok := c.reserved[cell]; !ok {
						c.reserved[cell] = own
					}
				}
			}
		}
	}
}

// markCell keeps the cell out from an end with a marker, where the marker
// goes when the line reaches it straight, see marker, for the edge with
// id: a run of another edge across it puts the marker on the border.
// Unlike reserved cells, others can still cross it when there is no
// other way, at a cost, see search.
func (c *canvas) markCell(end, next point, node *layout.Node, id edgeID, marker bool) {
	out := c.side(end, next, node)
	if !marker || out == 0 {
		return
	}

	// only when the line runs straight through it
	if d := (next.X-end.X)*dx(out) + (next.Y-end.Y)*dy(out); d < 2 || !straight(end, next) {
		return
	}
	cell := end.step(out)
	if _, ok := c.markers[cell]; !ok {
		c.markers[cell] = id
	}
}

// marked reports whether p is the marker cell of an edge other than id,
// see markCell
func (c *canvas) marked(p point, id edgeID) bool {
	owner, ok := c.markers[p]
	return ok && owner != id
}
