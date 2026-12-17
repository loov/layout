package hier

import (
	"math"
	"slices"
)

// Align picks how Position spreads nodes along their ranks.
type Align int

const (
	// Balanced centers nodes among their neighbors, keeping long edges
	// straight and the layout narrow, see positionSimplex
	Balanced Align = iota
	// Left lines nodes up with their first neighbor in the rank above
	// and packs them to the left
	Left
	// Right lines nodes up with their last neighbor in the rank above
	// and packs them to the right
	Right
)

// Position assigns node centers: rows by rank height, columns by network
// simplex when balanced and by Brandes-Köpf when aligned left or right.
// Unless Graph.Ortho, virtual nodes of long edges move so that the edges
// run diagonally; orthogonal routing wants them where positioning aligns
// them, in line with an end, to save bends. With Graph.CenterFans, a
// balanced node goes over the middle of its children.
func Position(graph *Graph, align Align) {
	PositionInitial(graph)
	if len(graph.Nodes) == 0 {
		return
	}

	switch align {
	case Left, Right:
		xs := brandesKoepf(graph, align == Left)
		for _, node := range graph.Nodes {
			node.Center.X = xs[node.ID]
		}
	default:
		positionSimplex(graph)
	}

	if !graph.Ortho {
		StraightenChains(graph)
	}
	flushLeft(graph)
	AlignClusterBorders(graph)
	if graph.Ortho {
		// lining borders up pushes nodes beside them aside, which
		// would leave the chains out of line again
		alignChains(graph)
	}
}

// StraightenChains moves virtual nodes towards the midpoint of their
// neighbors along the edge, as far as the room between the nodes beside
// them allows, so that long edges run diagonally instead of hooking at
// the end. Order within the ranks is kept, so crossings don't change.
func StraightenChains(graph *Graph) {
	graph.assignPos()
	graph.settleChains(func(layer Nodes, i int, node *Node) bool {
		// align the anchors, where the edges actually pass
		in, out := node.In[0], node.Out[0]
		want := (in.Center.X+in.Anchor+out.Center.X+out.Anchor)/2 - node.Anchor
		left, right := graph.room(layer, i, float32(math.Inf(-1)), float32(math.Inf(1)))
		want = min(max(want, left), right)
		if d := want - node.Center.X; d > settleTolerance || d < -settleTolerance {
			node.Center.X = want
			return true
		}
		return false
	})
}

// alignChains moves a virtual node in line with where its edge ends on
// the node before or after it, the nearer one that the room between the
// nodes beside it allows, so that an orthogonal edge jogs once there
// rather than on both sides of it. In line means as positioning measures
// it, from where the edge attaches, see endOffsets. Nodes stay within the
// drawing, so it keeps its width.
func alignChains(graph *Graph) {
	lo, hi := float32(math.Inf(1)), float32(math.Inf(-1))
	for _, node := range graph.Nodes {
		lo, hi = min(lo, node.Center.X-node.Radius.X), max(hi, node.Center.X+node.Radius.X)
	}
	// where node is in line with the edge from in, or the edge to out,
	// measured as positioning does, see endOffsets
	from, to := endOffsets(graph)
	lineUp := func(node, in, out *Node) (a, b float32) {
		kin, kout := [2]ID{in.ID, node.ID}, [2]ID{node.ID, out.ID}
		a = in.Center.X + in.Anchor + from[kin] - to[kin]
		b = out.Center.X + out.Anchor + to[kout] - from[kout]
		return a, b
	}
	graph.settleChains(func(layer Nodes, i int, node *Node) bool {
		in, out := node.In[0], node.Out[0]
		x := node.Center.X + node.Anchor
		a, b := lineUp(node, in, out)
		if abs(x-a) < settleTolerance || abs(x-b) < settleTolerance {
			return false
		}
		left, right := graph.room(layer, i, lo+node.Radius.X, hi-node.Radius.X)
		left, right = left+node.Anchor, right+node.Anchor
		if abs(b-x) < abs(a-x) {
			a, b = b, a
		}
		for _, want := range [2]float32{a, b} {
			if want >= left && want <= right {
				node.Center.X = want - node.Anchor
				return true
			}
		}
		return false
	})
}

const (
	// maxSettlePasses bounds the passes of settleChains; a move only
	// makes room for its neighbors, so few passes still move anything
	maxSettlePasses = 10
	// settleTolerance is how far off where it wants to be a node may be
	// and still count as in place
	settleTolerance = 0.5
)

// settleChains calls move on the virtual nodes of long edges, other than
// cluster borders, until none moves
func (graph *Graph) settleChains(move func(layer Nodes, i int, node *Node) bool) {
	for range maxSettlePasses {
		moved := false
		for _, layer := range graph.ByRank {
			for i, node := range layer {
				if node.IsChainLink() && !node.IsBorder() && move(layer, i, node) {
					moved = true
				}
			}
		}
		if !moved {
			break
		}
	}
}

// room narrows left and right to where the center of layer[i] can go,
// keeping Apart from the nodes beside it; unlike bounds, it works on
// centers as they are rather than on whole units
func (graph *Graph) room(layer Nodes, i int, left, right float32) (float32, float32) {
	node := layer[i]
	if i > 0 {
		l := layer[i-1]
		left = l.Center.X + l.Radius.X + node.Radius.X + graph.Apart(l, node)
	}
	if i+1 < len(layer) {
		r := layer[i+1]
		right = r.Center.X - r.Radius.X - node.Radius.X - graph.Apart(node, r)
	}
	return left, right
}

// endOffsets returns where, from the anchors of its ends, an edge
// attaches on them: packed ends of edges on a side of a node line up from
// its anchor on, in the order of the nodes they head to, see
// Graph.EndGap; with AlignPorts, an edge with Ports ends where they say,
// such as at a field of a record, rather than packed
func endOffsets(graph *Graph) (from, to map[[2]ID]float32) {
	from, to = map[[2]ID]float32{}, map[[2]ID]float32{}
	spread := func(node *Node, ends Nodes, at map[[2]ID]float32, key func(other *Node) [2]ID) {
		if graph.EndGap == 0 || node.Virtual || len(ends) < 2 {
			return
		}
		ends = slices.Clone(ends)
		slices.SortStableFunc(ends, func(a, b *Node) int { return a.Pos - b.Pos })
		gap := min(graph.EndGap, node.EndRoom/float32(len(ends)-1))
		for i, other := range ends {
			at[key(other)] = float32(i) * gap
		}
	}
	for _, node := range graph.Nodes {
		spread(node, node.Out, from, func(dst *Node) [2]ID { return [2]ID{node.ID, dst.ID} })
		spread(node, node.In, to, func(src *Node) [2]ID { return [2]ID{src.ID, node.ID} })
	}
	if graph.AlignPorts {
		for k, p := range graph.Ports {
			from[k], to[k] = p[0]*2*graph.Nodes[k[0]].Radius.X, p[1]*2*graph.Nodes[k[1]].Radius.X
		}
	}
	return from, to
}

// PositionInitial assigns rows and packs nodes left to right
func PositionInitial(graph *Graph) {
	top := float32(0)
	for _, nodes := range graph.ByRank {
		left := float32(0)

		halfrow := float32(0)
		for _, node := range nodes {
			halfrow = max(halfrow, node.Radius.Y)
		}

		top += halfrow
		for _, node := range nodes {
			node.Center.X = left + node.Radius.X
			node.Center.Y = top
			left = node.Center.X + node.Radius.X
		}
		top += halfrow
	}
}

// brandesKoepf computes x coordinates by Brandes-Köpf, aligning each node
// with its first neighbor in the rank above towards the side it compacts
// to: the left with left, otherwise the right.
func brandesKoepf(graph *Graph, left bool) []float32 {
	n := graph.NodeCount()

	// orient the problem so that we always compact "left"
	layers := make([]Nodes, len(graph.ByRank))
	for i, layer := range graph.ByRank {
		layers[i] = slices.Clone(layer)
		if !left {
			slices.Reverse(layers[i])
		}
	}

	pos := make([]int, n)
	layerOf := make([]Nodes, n)
	for _, layer := range layers {
		for i, node := range layer {
			pos[node.ID] = i
			layerOf[node.ID] = layer
		}
	}

	// upper neighbors sorted by position
	nbrs := make([]Nodes, n)
	for _, node := range graph.Nodes {
		nbrs[node.ID] = slices.Clone(node.In)
		slices.SortFunc(nbrs[node.ID], func(a, b *Node) int { return pos[a.ID] - pos[b.ID] })
	}

	// type 1 conflicts: non-inner segments crossing inner (virtual-virtual) segments
	conflict := map[[2]ID]bool{}
	inner := func(v *Node) *Node {
		if v.Virtual && len(nbrs[v.ID]) == 1 && nbrs[v.ID][0].Virtual {
			return nbrs[v.ID][0]
		}
		return nil
	}

	for i := 1; i < len(layers); i++ {
		layer, above := layers[i], layers[i-1]
		k0, l := 0, 0
		for l1, v := range layer {
			u := inner(v)
			if l1 != len(layer)-1 && u == nil {
				continue
			}
			k1 := len(above) - 1
			if u != nil {
				k1 = pos[u.ID]
			}
			for ; l <= l1; l++ {
				for _, w := range nbrs[layer[l].ID] {
					if k := pos[w.ID]; k < k0 || k > k1 {
						conflict[[2]ID{w.ID, layer[l].ID}] = true
					}
				}
			}
			k0 = k1
		}
	}

	// vertical alignment
	root := make([]*Node, n)
	align := make([]*Node, n)
	for _, node := range graph.Nodes {
		root[node.ID] = node
		align[node.ID] = node
	}
	for i := 1; i < len(layers); i++ {
		r := -1
		for _, v := range layers[i] {
			if len(nbrs[v.ID]) == 0 {
				continue
			}

			// the first neighbor towards the side the layout packs to
			if u := nbrs[v.ID][0]; !conflict[[2]ID{u.ID, v.ID}] && r < pos[u.ID] {
				align[u.ID] = v
				root[v.ID] = root[u.ID]
				align[v.ID] = root[v.ID]
				r = pos[u.ID]
			}
		}
	}

	// horizontal compaction: longest path over the block graph
	// (blocks = roots, edges between horizontally adjacent blocks). Blocks
	// line up the nodes' anchors, which keep sep apart, as in
	// positionSimplex; mirrored when compacting right
	side := float32(1)
	if !left {
		side = -1
	}
	sep := func(prev, node *Node) float32 {
		if left {
			return graph.sep(prev, node)
		}
		return graph.sep(node, prev)
	}

	x := make([]float32, n)
	placed := make([]bool, n)
	var place func(v *Node)
	place = func(v *Node) {
		if placed[v.ID] {
			return
		}
		placed[v.ID] = true
		for w := v; ; w = align[w.ID] {
			if p := pos[w.ID]; p > 0 {
				prev := layerOf[w.ID][p-1]
				u := root[prev.ID]
				place(u)
				x[v.ID] = max(x[v.ID], x[u.ID]+sep(prev, w))
			}
			if align[w.ID] == v {
				break
			}
		}
	}

	for _, node := range graph.Nodes {
		place(root[node.ID])
	}

	// node centers from the anchors
	final := make([]float32, n)
	for _, node := range graph.Nodes {
		final[node.ID] = side*x[root[node.ID].ID] - node.Anchor
	}
	return final
}

// margin includes the turning room of a route at the outside of a
// rank. A real node needs its extra room only beside another node.
func (graph *Graph) margin(node *Node, side int) float32 {
	if node.Virtual {
		return node.Radius.X + graph.Room[node.ID][side]
	}
	return node.Radius.X
}

// flushLeft moves the graph so that the leftmost node touches x = 0
func flushLeft(graph *Graph) {
	if len(graph.Nodes) == 0 {
		return
	}
	minleft := float32(math.Inf(1))
	for _, node := range graph.Nodes {
		minleft = min(minleft, node.Center.X-graph.margin(node, 0))
	}
	for _, node := range graph.Nodes {
		node.Center.X -= minleft
	}
}

// widthWeight is what the width of the layout costs against the length of
// edges along the ranks; chainWeight what a chain out of line costs, and
// bendWeight what an orthogonal edge off upright costs, against how far
// forks and joins are off center when positionSimplex breaks ties
const (
	widthWeight = 1
	chainWeight = 2
	bendWeight  = 32
)

// positionSimplex sets x by network simplex on an auxiliary graph, as
// Gansner et al. section 4.2 do: every edge gets a vertex below both of its
// ends, so that the cost of the edge is how far apart its ends are, and
// neighbors in a rank stay apart by their widths. Edges between virtual
// nodes weigh more, so that long edges run straight, and so do the edges
// of labels, so that a label stays beside its edge. The width of the
// layout costs too, so that a long edge bends rather than holding a gap
// open across every rank.
//
// Many layouts can cost the same, such as with a node anywhere between
// its two children; of those, simplex.balance moves towards the one that
// centers nodes among their neighbors, see Graph.Ortho.
func positionSimplex(graph *Graph) {
	s, lft, rgt := positionGraph(graph)
	s.run()
	balanceTies(graph, s)
	x := make([]float32, graph.NodeCount())
	for _, node := range graph.Nodes {
		x[node.ID] = float32(s.rank[node.ID])
	}
	if graph.CenterFans {
		centerFans(graph, x, float32(s.rank[lft]), float32(s.rank[rgt]))
	}
	for _, node := range graph.Nodes {
		node.Center.X = x[node.ID] - node.Anchor
	}
}

// positionGraph returns the auxiliary graph of positionSimplex, with the
// vertices that bound the ranks on the left and the right
func positionGraph(graph *Graph) (s *simplex, lft, rgt int32) {
	n := graph.NodeCount()
	edges := 0
	for _, node := range graph.Nodes {
		edges += len(node.Out)
	}

	// two more vertices bound the ranks on the left and the right, and
	// the edge between them costs the width of the drawing; edges along a
	// rank, see Flat, get a vertex each after them
	s = &simplex{n: int32(n + edges + 2 + len(graph.Flat))}
	lft, rgt = int32(n+edges), int32(n+edges+1)
	s.addEdge(lft, rgt, widthWeight, 0)
	for _, layer := range graph.ByRank {
		if len(layer) > 0 {
			first, last := layer[0], layer[len(layer)-1]
			s.addEdge(lft, int32(first.ID), 0, int32(math.Ceil(float64(graph.margin(first, 0)+first.Anchor))))
			s.addEdge(int32(last.ID), rgt, 0, int32(math.Ceil(float64(graph.margin(last, 1)-last.Anchor))))
		}
		for i := 1; i < len(layer); i++ {
			a, b := layer[i-1], layer[i]
			// anchors line up, a node reaches Radius.X past its center
			s.addEdge(int32(a.ID), int32(b.ID), 0, int32(graph.sep(a, b)))
		}
	}

	// an edge to a label carrier keeps straighter than a long edge
	// leaving a node, the label beside it rather than between its bends
	weight := func(src, dst *Node) float32 {
		omega := float32(1)
		switch {
		case src.Virtual && dst.Virtual:
			omega = 8
		case src.Carrier || dst.Carrier:
			omega = 4
		case src.Virtual || dst.Virtual:
			omega = 2
		}
		// orthogonally, a label carrier between two nodes goes anywhere
		// between them at the same cost and jogs on both sides; in line
		// with the node below, the edge jogs once, above the label
		if graph.AlignPorts && src.Carrier && !dst.Virtual {
			omega *= 2
		}

		return omega * graph.Weight(src, dst)
	}

	from, to := endOffsets(graph)
	v := int32(n)
	for _, src := range graph.Nodes {
		for _, dst := range src.Out {
			w := weight(src, dst)
			// |x(src) + from - x(dst) - to| at the least cost
			k := [2]ID{src.ID, dst.ID}
			d := int32(math.Round(float64(from[k] - to[k])))
			s.addEdge(v, int32(src.ID), w, max(0, -d))
			s.addEdge(v, int32(dst.ID), w, max(0, d))
			v++
		}
	}

	// an edge along a rank costs how far apart its ends are too, which
	// keeps a node with only such edges beside the ones it has them to;
	// one that isn't drawn only orders its ends, and pulling them
	// together could bend the edges that are
	v = int32(n + edges + 2)
	for _, flat := range graph.Flat {
		w := graph.Weight(flat[0], flat[1])
		if graph.Unseen[[2]ID{flat[0].ID, flat[1].ID}] {
			w = 0
		}
		s.addEdge(v, int32(flat[0].ID), w, 0)
		s.addEdge(v, int32(flat[1].ID), w, 0)
		v++
	}

	return s, lft, rgt
}

// balanceTies breaks the ties the costs of s leave, see simplex.balance:
// a move scores by how far forks and joins end up off the median of their
// neighbors, as Diagnose measures unbalance, and by how straight edges
// run: chains in line when edges are drawn through their bends, edges
// upright when routed orthogonally
func balanceTies(graph *Graph, s *simplex) {
	n := graph.NodeCount()
	var at []int32
	cost := func(node *Node) float32 {
		x := s.rank[node.ID]
		total := float32(0)
		for _, nbrs := range [2]Nodes{node.In, node.Out} {
			if node.Virtual || len(nbrs) < 2 {
				continue
			}
			at = at[:0]
			for _, nb := range nbrs {
				at = append(at, s.rank[nb.ID])
			}
			slices.Sort(at)
			lo, hi := medians(len(at))
			total += abs(float32(x) - float32(at[lo]+at[hi])/2)
		}

		if !graph.Ortho {
			if node.IsChainLink() {
				total += chainWeight * abs(float32(2*x-s.rank[node.In[0].ID]-s.rank[node.Out[0].ID]))
			}
		} else {
			for _, out := range node.Out {
				if s.rank[out.ID] != x {
					total += bendWeight
				}
			}
		}
		return total
	}

	// the nodes a move of side changes the cost of
	seen := make([]int32, n)
	epoch := int32(0)
	var touched Nodes
	touch := func(node *Node) {
		if seen[node.ID] != epoch {
			seen[node.ID] = epoch
			touched = append(touched, node)
		}
	}

	s.balance(func(side []int32, delta int32) float32 {
		epoch++
		touched = touched[:0]
		for _, v := range side {
			if v >= int32(n) {
				continue
			}
			node := graph.Nodes[v]
			touch(node)
			for _, nb := range node.In {
				touch(nb)
			}
			for _, nb := range node.Out {
				touch(nb)
			}
		}

		gain := float32(0)
		for _, node := range touched {
			gain += cost(node)
		}
		for _, v := range side {
			s.rank[v] += delta
		}
		for _, node := range touched {
			gain -= cost(node)
		}
		for _, v := range side {
			s.rank[v] -= delta
		}
		return gain
	})
}

// centerFans puts a node with several children over the middle of them,
// from the bottom up, as far as its neighbors in the rank let it, in x,
// within lo and hi; the children are the nodes right below, or below
// ranks of labels only, along edges that merge into the fork: not long
// edges past other nodes, nor edges with labels. The edges stretched over
// ranks of labels only run on in line with the node they end at, so that
// forks fork right below their node.
func centerFans(graph *Graph, x []float32, lo, hi float32) {
	hasReal := make([]bool, len(graph.ByRank))
	for r, layer := range graph.ByRank {
		hasReal[r] = slices.ContainsFunc(layer, func(node *Node) bool { return !node.Virtual })
	}
	child := func(c *Node) *Node {
		for c.Virtual && len(c.Out) == 1 {
			if hasReal[c.Rank] || c.Carrier {
				return nil
			}
			c = c.Out[0]
		}

		return c
	}

	for r := len(graph.ByRank) - 1; r >= 0; r-- {
		layer := graph.ByRank[r]
		for i, node := range layer {
			if node.Virtual {
				continue
			}
			first, last := float32(math.Inf(1)), float32(math.Inf(-1))
			children := 0
			for _, out := range node.Out {
				if c := child(out); c != nil && !c.Virtual {
					first, last = min(first, x[c.ID]), max(last, x[c.ID])
					children++
				}
			}
			if children < 2 {
				continue
			}
			left, right := graph.bounds(x, layer, i, lo+node.Radius.X+node.Anchor, hi-node.Radius.X+node.Anchor)
			if left <= right {
				x[node.ID] = min(max((first+last)/2, left), right)
			}
		}
	}

	for r, layer := range graph.ByRank {
		if hasReal[r] {
			continue
		}
		for i, node := range layer {
			if !node.Virtual || node.Carrier || len(node.Out) != 1 {
				continue
			}
			end := child(node.Out[0])
			if end == nil {
				continue
			}
			left, right := graph.bounds(x, layer, i, float32(math.Inf(-1)), float32(math.Inf(1)))
			x[node.ID] = min(max(x[end.ID], left), right)
		}
	}
}

// sep is how far apart the anchors of a and b, neighbors in a rank with a
// before b, keep at least: a node reaches Radius.X past its center, and
// Apart more, rounded up to the whole units positionSimplex works in
func (graph *Graph) sep(a, b *Node) float32 {
	return float32(math.Ceil(float64(a.Radius.X - a.Anchor + b.Radius.X + b.Anchor + graph.Apart(a, b))))
}

// bounds narrows left and right to where the anchor of layer[i] can go,
// with x the anchors of the nodes, keeping sep from its neighbors
func (graph *Graph) bounds(x []float32, layer Nodes, i int, left, right float32) (float32, float32) {
	node := layer[i]
	if i > 0 {
		a := layer[i-1]
		left = x[a.ID] + graph.sep(a, node)
	}
	if i+1 < len(layer) {
		b := layer[i+1]
		right = x[b.ID] - graph.sep(node, b)
	}
	return left, right
}

// FitsPositions checks the width constraints before positionGraph
// narrows separations and margins to int32.
func (graph *Graph) FitsPositions() bool {
	for _, layer := range graph.ByRank {
		if len(layer) == 0 {
			continue
		}
		first, last := layer[0], layer[len(layer)-1]
		width := math.Ceil(float64(graph.margin(first, 0)+first.Anchor)) + math.Ceil(float64(graph.margin(last, 1)-last.Anchor))
		for i := 1; i < len(layer); i++ {
			width += float64(graph.sep(layer[i-1], layer[i]))
		}
		if !(width >= 0 && width < math.MaxInt32) {
			return false
		}
	}
	return true
}
