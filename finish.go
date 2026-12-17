package layout

import (
	"cmp"
	"math"
	"slices"

	"github.com/loov/layout/internal/hier"
)

// finish places the nodes, clusters, edges and labels where the
// positions in the hierarchical graph put them
func (c *hierComponent) finish() {
	c.route()
	c.placeFlatLabels()
	nudgeLabels(c.graphdef.Edges, c.graphdef.Nodes, c.graphdef.Clusters, c.graphdef.EdgePadding, c.graphdef.CornerRadius(), nil)
}

// route places the nodes, clusters and edges; the edges don't route
// around the labels that finish places after them
func (c *hierComponent) route() {
	c.placeNodes()
	c.placeClusters()
	byRank := c.realByRank()
	paths := c.rankPaths()
	c.flatPaths(paths, byRank)
	c.assignPaths(paths, byRank)
	c.netTrunks()
	c.crossLabelBands()
	c.shapePaths()
}

// placeNodes assigns final positions, off the center of nodes widened for
// loops
func (c *hierComponent) placeNodes() {
	for nodedef, id := range c.nodes {
		node := c.graph.Nodes[id]
		nodedef.Center.X = Length(node.Center.X) + c.loopShift(nodedef)
		nodedef.Center.Y = Length(node.Center.Y)
	}
}

// placeClusters boxes the clusters: boxes span their borders
// horizontally and their members vertically, with room for the label on
// top; inner boxes are finished first so that outer boxes can enclose
// them. A box side keeps to the inner half of its border, so that the
// boxes of neighboring borders are apart.
func (c *hierComponent) placeClusters() {
	byDepth := slices.Clone(c.graphdef.Clusters)
	slices.SortStableFunc(byDepth, func(a, b *lcluster) int { return b.depth() - a.depth() })
	for _, clusterdef := range byDepth {
		clusterdef.TopLeft = Vector{Length(math.Inf(1)), Length(math.Inf(1))}
		clusterdef.BottomRight = Vector{Length(math.Inf(-1)), Length(math.Inf(-1))}
	}
	for _, clusterdef := range byDepth {
		cluster := c.clusters[clusterdef]
		left, right := Length(math.Inf(1)), Length(math.Inf(-1))
		for i := range cluster.Left {
			left = min(left, Length(cluster.Left[i].Center.X-cluster.Left[i].Radius.X/2))
			right = max(right, Length(cluster.Right[i].Center.X+cluster.Right[i].Radius.X/2))
		}
		top, bottom := Length(math.Inf(1)), Length(math.Inf(-1))
		for _, nodedef := range clusterdef.Nodes {
			top = min(top, nodedef.Top())
			bottom = max(bottom, nodedef.Bottom())
		}
		top -= c.graphdef.RowPadding / 2
		bottom += c.graphdef.RowPadding / 2
		// enclose nested boxes
		left, top = min(left, clusterdef.TopLeft.X), min(top, clusterdef.TopLeft.Y)
		right, bottom = max(right, clusterdef.BottomRight.X), max(bottom, clusterdef.BottomRight.Y)
		if c.graphdef.RankDir == BottomToTop {
			bottom += c.labelRow(clusterdef)
		} else {
			top -= c.labelRow(clusterdef)
		}
		if clusterdef.Label != "" && c.graphdef.RankDir.Sideways() {
			if short := c.graphdef.labelSpan(clusterdef.Label) - (bottom - top); short > 0 {
				up := Length(0.5)
				if f, ok := c.labelUp[c.clusters[clusterdef]]; ok {
					up = Length(f)
				}
				top, bottom = top-short*up, bottom+short*(1-up)
			}
		}
		clusterdef.TopLeft = Vector{left, top}
		clusterdef.BottomRight = Vector{right, bottom}
		if parent := clusterdef.Parent; parent != nil {
			pad := c.graphdef.RowPadding / 2
			parent.TopLeft = Vector{min(parent.TopLeft.X, left), min(parent.TopLeft.Y, top-pad)}
			parent.BottomRight = Vector{max(parent.BottomRight.X, right), max(parent.BottomRight.Y, bottom+pad)}
		}
	}
}

// realByRank returns the real nodes per rank, obstacles for edge routing
func (c *hierComponent) realByRank() [][]*lnode {
	byRank := slices.Grow(c.byRank[:0], len(c.graph.ByRank))[:len(c.graph.ByRank)]
	for r := range byRank {
		byRank[r] = byRank[r][:0]
	}
	c.byRank = byRank
	for _, node := range c.graph.Nodes {
		if !node.Virtual {
			byRank[node.Rank] = append(byRank[node.Rank], c.reverse[node.ID])
		}
	}
	return byRank
}

// rankPaths returns the paths of the edges between ranks, along their
// virtual nodes, by the hierarchical nodes they join; labels go beside the
// middle virtual node
func (c *hierComponent) rankPaths() map[*hier.Edge]Path {
	// assignPaths copies the paths out, so they live in a block that
	// the next route reuses
	edgePaths := c.edgePaths
	if edgePaths == nil {
		edgePaths = make(map[*hier.Edge]Path, len(c.graphdef.Edges))
		c.edgePaths = edgePaths
	}
	clear(edgePaths)
	block := c.pathBlock[:0]
	for _, e := range c.graph.Edges() {
		if e.Flat {
			continue // see flatPaths
		}
		sourcedef := c.reverse[e.From.ID]
		// the ends, a point past a flat label and one for every
		// virtual node, sized at once
		n := 3 + len(e.Chain)
		if cap(block)-len(block) < n {
			block = make(Path, 0, max(2*cap(block), n, 64))
		}
		path := block[len(block) : len(block) : len(block)+n]
		block = block[:len(block)+n]
		path = append(path, sourcedef.BottomCenter().Add(Vector{X: c.packed(sourcedef)}))
		if below := sourcedef.Center.Y + c.flatBelow[sourcedef]; c.graphdef.Splines != SplinesOrtho && below > path[0].Y {
			// past the label beside the node first, see reserveFlatLabels
			path = append(path, Vector{path[0].X, below})
		}

		for _, target := range e.Chain {
			point := Vector{Length(target.Center.X), Length(target.Center.Y)}
			if edges, ok := c.labelNode[target]; ok {
				point.X = Length(target.Center.X + target.Anchor)
				// labels sit right beside the line, stacked vertically
				// around the node's center
				var height Length
				for _, edge := range edges {
					height += 2 * edge.LabelRadius.Y
				}
				y := point.Y - height/2
				side := Length(labelSide(c.graphdef.RankDir))
				for _, edge := range edges {
					edge.LabelPos = Vector{X: point.X + side*(c.graphdef.EdgePadding+edge.LabelRadius.X), Y: y + edge.LabelRadius.Y}
					y += 2 * edge.LabelRadius.Y
				}
			}
			path = append(path, point)
		}

		targetdef := c.reverse[e.To.ID]
		path = append(path, targetdef.TopCenter().Add(Vector{X: c.packed(targetdef)}))

		// clip ends to node outlines so fan-ins don't converge on one
		// point; packed ends stay at the first end, where they line up
		if !c.pack {
			path[0] = sourcedef.Boundary(path[1])
			path[len(path)-1] = targetdef.Boundary(path[len(path)-2])
		}

		edgePaths[e] = path
	}

	c.pathBlock = block
	return edgePaths
}

// flatPaths adds the paths of flat edges, which run sideways along the
// rank, arcing over nodes in between; overlapping arcs stack, narrower
// ones below
func (c *hierComponent) flatPaths(edgePaths map[*hier.Edge]Path, byRank [][]*lnode) {
	type arc struct {
		flat   *hier.Edge
		lo, hi Length
		top    Length
		level  int
	}
	var arcs []*arc
	for _, flat := range c.graph.Edges() {
		if !flat.Flat {
			continue
		}
		sourcedef, targetdef := c.reverse[flat.From.ID], c.reverse[flat.To.ID]
		if posApart(flat.From, flat.To) <= 1 {
			path := []Vector{sourcedef.Boundary(targetdef.Center), targetdef.Boundary(sourcedef.Center)}
			edgePaths[flat] = path
			continue
		}
		a := &arc{flat: flat, top: min(sourcedef.Top(), targetdef.Top())}
		a.lo, a.hi = min(sourcedef.Center.X, targetdef.Center.X), max(sourcedef.Center.X, targetdef.Center.X)
		for _, node := range byRank[flat.From.Rank] {
			if node.Center.X > a.lo && node.Center.X < a.hi {
				a.top = min(a.top, node.Top())
			}
		}
		arcs = append(arcs, a)
	}

	slices.SortStableFunc(arcs, func(a, b *arc) int { return cmp.Compare(a.hi-a.lo, b.hi-b.lo) })
	for i, a := range arcs {
		for _, below := range arcs[:i] {
			if below.flat.From.Rank == a.flat.From.Rank && below.lo <= a.hi && a.lo <= below.hi {
				a.level = max(a.level, below.level+1)
				a.top = min(a.top, below.top)
			}
		}

		sourcedef, targetdef := c.reverse[a.flat.From.ID], c.reverse[a.flat.To.ID]
		y := a.top - 2*c.graphdef.EdgePadding*Length(a.level+1)
		edgePaths[a.flat] = []Vector{
			sourcedef.TopCenter(),
			{sourcedef.Center.X, y},
			{targetdef.Center.X, y},
			targetdef.TopCenter(),
		}
	}
}

// placeLoop routes the self-loop edge and places its label
func (c *hierComponent) placeLoop(edge *ledge, loops *loopCount) {
	edge.Path = c.graphdef.loopPath(edge, c.loopWidth, c.loopHeight, loops.next(edge), loops.count[edge.From], true)
	// beside the far side of the loop
	loopMid := midpoint(edge.Path[0], edge.Path[len(edge.Path)-1]).Y
	edge.LabelPos = Vector{X: edge.From.Right() + c.loopWidth + c.graphdef.EdgePadding + edge.LabelRadius.X, Y: loopMid}
	if edge.ported() {
		// ported loops can sit on any side; label the middle of the loop
		mid := edge.Path.middle()
		d := mid.Sub(edge.From.Center)
		if !d.IsZero() {
			d = d.Unit()
			gap := c.graphdef.EdgePadding + reach(d, edge.LabelRadius)
			edge.LabelPos = mid.Add(d.Scale(gap))
		}
	}
}

// assignPaths gives every edge its path, self-loops their own; edges
// that run as one hierarchical edge share one route, so they are spread out
func (c *hierComponent) assignPaths(edgePaths map[*hier.Edge]Path, byRank [][]*lnode) {
	obstacles := newObstacles(byRank, c.graphdef.EdgePadding)
	loops := countLoops(c.graphdef.Edges)
	type flatPair struct {
		a, b     *lnode
		from, to Compass
	}
	flat := map[flatPair][]*ledge{}

	for _, edge := range c.graphdef.Edges {
		if edge.loop() {
			c.placeLoop(edge, loops)
			continue
		}

		e, reversed := c.hierEdge(edge)
		path, ok := edgePaths[e]
		if !ok {
			continue
		}
		if reversed {
			path = path.reversed() // the edge was reversed to break a cycle
		}

		// pinned ports override the automatic attachment points here
		// already, as offsetPath offsets the lanes from the ends
		if edge.FromPort != CompassAuto {
			path = append([]Vector{edge.From.CompassPoint(edge.FromPort)}, path[1:]...)
		}
		if edge.ToPort != CompassAuto {
			path = append(path[:len(path)-1:len(path)-1], edge.To.CompassPoint(edge.ToPort))
		}

		if n := c.laneCount[e]; n > 1 {
			// a straight edge between neighbors along a rank
			along := len(path) == 2 && edge.flat
			spacing := 2 * c.graphdef.EdgePadding
			if along {
				spacing = c.laneSpacing()
			}
			offset := centeredOffset(edge.lane, n, spacing)
			path = offsetPath(path, offset, edge.From, edge.To, along)
		}

		// offsetPath moved the ends onto the node boundaries, so put the
		// pinned ones back; into the edge's own path, which straightening's
		// trials route again and the jogs grew last time
		path = append(edge.Path[:0], path...)
		if edge.FromPort != CompassAuto {
			path[0] = edge.From.CompassPoint(edge.FromPort)
		}
		if edge.ToPort != CompassAuto {
			path[len(path)-1] = edge.To.CompassPoint(edge.ToPort)
		}
		if edge.FromField != "" {
			path[0] = c.graphdef.fieldEnd(edge.From, edge.FromField, edge.FromPort, path[1])
		}
		if edge.ToField != "" {
			path[len(path)-1] = c.graphdef.fieldEnd(edge.To, edge.ToField, edge.ToPort, path[len(path)-2])
		}
		edge.turns = nil
		if c.graphdef.Splines == SplinesOrtho && edge.flat && edge.ported() {
			key := flatPair{edge.From, edge.To, fieldSide(edge.FromPort), fieldSide(edge.ToPort)}
			flat[key] = append(flat[key], edge)
		}
		if c.graphdef.Splines != SplinesOrtho && !edge.flat {
			// around nodes once the ends are final, ports and fields
			// included; orthogonal edges run on virtual node columns and
			// rank channels, which are free of nodes by construction
			path = routeAroundClusters(path, c.graphdef.Clusters, edge.From, edge.To, c.graphdef.EdgePadding)
			path = routeAround(path, obstacles, edge.From, edge.To, c.graphdef.EdgePadding)
		}
		edge.Path = path
	}

	// Match the order of the free ends to the pins across the gap.
	for pair, edges := range flat {
		along := func(edge *ledge) Length {
			p, side := edge.Path[0], pair.from
			if side == CompassAuto {
				p, side = edge.Path[len(edge.Path)-1], pair.to
			}
			if sideways(side) {
				return p.Y
			}
			return p.X
		}
		slices.SortStableFunc(edges, func(a, b *ledge) int { return cmp.Compare(along(a), along(b)) })
		for i, edge := range edges {
			if path, turns := c.flatPortPath(edge, i, len(edges)); path != nil {
				edge.Path, edge.turns = path, turns
			}
		}
	}
}

// crossLabelBands makes an edge cutting across a label on its way past it
// in the label's rank run straight across the band of the labels there
// instead
func (c *hierComponent) crossLabelBands() {
	if c.graphdef.Splines == SplinesOrtho {
		return
	}
	band := map[Length]Length{} // half heights by the y of their rank
	for node := range c.labelNode {
		y := Length(node.Center.Y)
		band[y] = max(band[y], Length(node.Radius.Y))
	}
	// along the rank as far as nudgeLabels keeps lines from a label
	pad := Vector{X: c.graphdef.EdgePadding, Y: c.graphdef.EdgePadding / 2}
	cuts := func(edge *ledge, a, b Vector, own bool) bool {
		for _, other := range c.graphdef.Edges {
			if (other != edge || own) && other.Label != "" && centeredRect(other.LabelPos, other.LabelRadius.Add(pad)).hitBy(a, b) {
				return true
			}
		}

		return false
	}

	for _, edge := range c.graphdef.Edges {
		for i := len(edge.Path) - 2; i >= 1; i-- {
			prev, p, next := edge.Path[i-1], edge.Path[i], edge.Path[i+1]
			h, ok := band[p.Y]
			in, out := cuts(edge, prev, p, false), cuts(edge, p, next, false)
			if !ok || !in && !out {
				continue
			}
			// straight only across the halves of the band where it cuts a
			// label, its own too once it runs straight, so that the other
			// half keeps to its neighbors
			in = in || cuts(edge, prev, p, true)
			out = out || cuts(edge, p, next, true)
			if prev.Y > p.Y {
				h = -h // reversed edges run up
			}
			a, b := Vector{X: p.X, Y: p.Y - h}, Vector{X: p.X, Y: p.Y + h}
			if !in {
				a = p
			}
			if !out {
				b = p
			}
			edge.Path = slices.Replace(edge.Path, i, i+1, a, b)
		}
	}
}

// shapePaths routes the paths as the splines of the graph ask for
func (c *hierComponent) shapePaths() {
	if c.graphdef.Splines == SplinesOrtho {
		// row extents per rank: real node boxes, virtual nodes are flat
		rows := make([][2]Length, len(c.graph.ByRank))
		for r, layer := range c.graph.ByRank {
			rows[r] = [2]Length{Length(math.Inf(1)), Length(math.Inf(-1))}
			for _, node := range layer {
				top, bottom := Length(node.Center.Y), Length(node.Center.Y)
				if !node.Virtual {
					top, bottom = c.reverse[node.ID].Top(), c.reverse[node.ID].Bottom()
				}
				rows[r][0], rows[r][1] = min(rows[r][0], top), max(rows[r][1], bottom)
			}
		}

		orthoEdges(c.graphdef, rows, c.graphdef.EdgePadding, c.pack)
	} else {
		spreadWaypoints(c.graphdef.Edges, c.graphdef.Nodes, c.graphdef.EdgePadding)
		spreadEnds(c.graphdef, endSpacing)
	}
	if c.graphdef.Splines == SplinesRounded {
		clearCorners(c.graphdef.Edges, c.graphdef.Nodes, c.graphdef.CornerRadius(), c.graphdef.EdgePadding)
	}
	if c.graphdef.Splines == SplinesLine {
		for _, edge := range c.graphdef.Edges {
			if !edge.loop() && len(edge.Path) > 2 {
				from, to := edge.Path[0], edge.Path[len(edge.Path)-1]
				if edge.freeStart() {
					from = edge.From.Boundary(edge.To.Center)
				}
				if edge.freeEnd() {
					to = edge.To.Boundary(edge.From.Center)
				}
				edge.Path = []Vector{from, to}
			}
		}
	}
}

// placeFlatLabels places the labels of edges along a rank, which have no
// node of their own: above the middle of the topmost segment, outside an
// arc, or between neighbors in the room made for them: above the edge top
// to bottom, clear of the borders of the nodes, and below in the frame
// otherwise, which is right of the edge sideways
func (c *hierComponent) placeFlatLabels() {
	side := Length(1) // labels between neighbors go below, or above at -1
	if c.graphdef.RankDir == TopToBottom {
		side = -1
	}
	for _, edge := range c.graphdef.Edges {
		from, to := c.hends(edge)
		if edge.Label == "" || edge.loop() || from.Rank != to.Rank || len(edge.Path) < 2 {
			continue
		}
		if besideOnRank(from, to) {
			a, b := edge.Path[0], edge.Path[len(edge.Path)-1]
			y := max(a.Y, b.Y)
			if side < 0 {
				y = min(a.Y, b.Y)
			}
			edge.LabelPos = Vector{X: midpoint(a, b).X, Y: y + side*(c.graphdef.EdgePadding+edge.LabelRadius.Y)}
			continue
		}
		top := 0
		for i := 1; i+1 < len(edge.Path); i++ {
			if edge.Path[i].Y+edge.Path[i+1].Y < edge.Path[top].Y+edge.Path[top+1].Y {
				top = i
			}
		}
		a, b := edge.Path[top], edge.Path[top+1]
		edge.LabelPos = Vector{X: midpoint(a, b).X, Y: min(a.Y, b.Y) - c.graphdef.EdgePadding - edge.LabelRadius.Y}
	}
}
