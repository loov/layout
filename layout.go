package layout

import (
	"cmp"
	"math"
	"slices"

	"github.com/loov/layout/internal/hier"
)

const epsilon = 1e-6

// peripheryGap is the distance between a node's extra outlines
const peripheryGap = 4 * Point

// pointRadius is the default radius of a PointShape node
const pointRadius = 3 * Point

// Hierarchical lays out the graph top-down in ranks (Sugiyama style):
// cycles are broken, nodes are assigned to ranks, ordered within ranks to
// reduce crossings, positioned, and finally edge paths are computed.
//
// The graph is not modified. It fails when an edge refers to a node that
// is not part of the graph.
func Hierarchical(graph *Graph, opts Options) (*Layout, error) {
	if err := graph.validate(); err != nil {
		return nil, err
	}
	trimmed, loops := withoutNetLoops(graph)
	// the turns are picked on layouts without lifted runs, see liftRuns,
	// which moves parts and could sway them
	orient := turnNodes(trimmed, opts)
	l := layoutTurned(trimmed, opts, orient, turnPass{lift: true})
	if loops != nil {
		l.restoreEdges(graph, loops)
	}
	return l, nil
}

// turnPass says how layoutTurned treats the turned layout.
type turnPass struct {
	// free leaves the ports of the nodes that may turn free, as turning
	// them moves them all
	free bool
	// lift lifts runs, see liftRuns
	lift bool
}

// layoutTurned lays out a validated graph with its nodes turned as orient
// says, see Node.Turns.
func layoutTurned(graph *Graph, opts Options, orient map[*Node]Orientation, pass turnPass) *Layout {
	work := newWorkGraph(graph)
	work.ForText = opts.ForText
	work.turn(orient, pass.free)
	hierarchical(work, opts)
	work.placeEndLabels()
	l := work.result()
	if !opts.NoCompact && work.Splines == SplinesOrtho && !work.Pinned {
		grid := pointGrid(l.Graph)
		if work.ForText {
			grid = textGrid(l.Graph)
		}
		compact(l, grid, opts.Ranks.free(graph))
		if !work.ForText {
			straightenJogs(l)
			if pass.lift {
				liftRuns(l)
			}
			slideFieldEnds(l, work.trackSpace())
			clearMarkedEnds(l)
		}
	}
	finishPorts(l, work)
	l.Wires = wires(l)
	l.Junctions = nil
	for _, w := range l.Wires {
		l.Junctions = append(l.Junctions, w.Junctions...)
	}
	return l
}

// Options tunes the hierarchical layout. The zero value gives the defaults.
type Options struct {
	// OrderIterations is the number of crossing reduction sweeps;
	// 0 uses the default of 24. More sweeps can help on large graphs.
	OrderIterations int
	// OrderGroups moves whole subtrees while ordering: mirrored, or
	// swapped with the one beside them, across all their ranks. It finds
	// fewer crossings than sweeps alone, in about twice the time.
	OrderGroups bool
	// NoRankBalance keeps nodes that could go on several ranks at the
	// topmost one instead of spreading them over the least crowded ranks.
	NoRankBalance bool
	// Align shifts nodes along their ranks, see Align constants.
	Align Align
	// ForText lays the graph out for format/text: ortho splines, rows
	// between ranks for the horizontal runs and arrowheads, and nodes
	// sized in character cells, compacted as Compact does unless the
	// layout is pinned. Layout.Graph has the changed settings.
	ForText bool
	// NoCompact leaves the room in the layout. Otherwise, with ortho
	// splines, which ForText uses, the layout is compacted after routing:
	// nodes, the runs of edges, labels and clusters are pushed together
	// along x and then y, while edges stretch and shrink to follow, and
	// the nodes of a rank stay in line. Edges keep their crossings and
	// nodes their order. Other splines are not compacted: sloped segments
	// would have to stay rigid and compact little. For ForText it moves
	// objects by whole character cells; format/text draws a layout as it
	// is, so one left uncompacted keeps all its room.
	NoCompact bool
	// Ranks picks whether compaction keeps the nodes of a rank in line,
	// see Ranks constants. It needs compaction, see NoCompact.
	Ranks Ranks
}

// Ranks picks whether compaction keeps the nodes of a rank in line.
type Ranks int

const (
	// RanksAuto frees the ranks of graphs with nets, see Edge.Net, and
	// ties those of others.
	RanksAuto Ranks = iota
	// RanksTied keeps the nodes of a rank in line.
	RanksTied
	// RanksFree lets compaction move each node across its rank on its
	// own, as a schematic places parts where their wires are shortest.
	// An edge still keeps its head past its tail, or level with it on
	// one rank.
	RanksFree
)

// free reports whether the ranks of graph are free, see Ranks
func (r Ranks) free(graph *Graph) bool {
	return r == RanksFree || r == RanksAuto && slices.ContainsFunc(graph.Edges, netEdge)
}

// Align picks how nodes are spread along their ranks. In left-to-right
// and right-to-left layouts, left is the top and right the bottom.
type Align int

const (
	// AlignBalanced centers nodes among their neighbors, keeping long
	// edges straight and the layout narrow.
	AlignBalanced Align = iota
	// AlignLeft puts nodes over their first neighbor in the rank before
	// and packs the layout to the left.
	AlignLeft
	// AlignRight puts nodes over their last neighbor in the rank before
	// and packs the layout to the right.
	AlignRight
)

// Presets for Options: Fast trades crossings for speed on large graphs,
// Quality spends more sweeps and moves subtrees looking for a better order.
var (
	Fast    = Options{OrderIterations: 4}
	Quality = Options{OrderIterations: 96, OrderGroups: true}
)

// labelSide is the side of an edge, in the top to bottom frame, that its
// label goes on: right of downward edges, and above sideways ones, which
// is the left in the frame
func labelSide(dir RankDir) float32 {
	if dir.Sideways() {
		return -1
	}
	return 1
}

// compassInRankFrame maps a physical port into the top-to-bottom frame.
func compassInRankFrame(port Compass, dir RankDir) Compass {
	compass := [...]Compass{North, NorthEast, East, SouthEast, South, SouthWest, West, NorthWest}
	i := slices.Index(compass[:], port)
	if i < 0 {
		return port // automatic and center ports do not change
	}
	switch dir {
	case LeftToRight:
		return compass[(14-i)%8]
	case RightToLeft:
		return compass[(i+6)%8]
	case BottomToTop:
		return compass[(12-i)%8]
	default:
		return port
	}
}

// hierarchical lays out the working copy of a validated graph.
func hierarchical(graphdef *lgraph, opts Options) {
	if opts.OrderIterations <= 0 {
		opts.OrderIterations = hier.DefaultOrderIterations
	}
	if graphdef.ForText {
		graphdef.prepareText()
	}
	graphdef.assignDefaults()
	if graphdef.Pinned {
		layoutPinned(graphdef)
		return
	}
	graphdef.reserveStubs()
	graphdef.resolveFields()

	// edges are updated in place below, an edge listed twice only once
	edges := uniqueEdges(graphdef.Edges)

	// Compass directions are physical directions, of the nodes as they
	// are turned, so map them into the rank frame the layout works in.
	for _, edge := range edges {
		edge.FromPort = compassInRankFrame(edge.From.orient.Turn(edge.FromPort), graphdef.RankDir)
		edge.ToPort = compassInRankFrame(edge.To.orient.Turn(edge.ToPort), graphdef.RankDir)
	}

	// lay out top to bottom in a transposed/flipped frame, then map back
	sideways := graphdef.RankDir.Sideways()
	swapRadii := func() {
		for _, node := range graphdef.Nodes {
			node.Radius.X, node.Radius.Y = node.Radius.Y, node.Radius.X
			node.pad.X, node.pad.Y = node.pad.Y, node.pad.X
		}
		for _, edge := range edges {
			edge.LabelRadius.X, edge.LabelRadius.Y = edge.LabelRadius.Y, edge.LabelRadius.X
		}
	}

	if sideways {
		swapRadii()
	}
	defer func() {
		// mirror within the bounds, measured in the frame, so that flipped
		// layouts keep their margins
		lo, hi := graphdef.Bounds()
		if sideways {
			swapRadii()
		}
		transform := func(p Vector) Vector {
			switch graphdef.RankDir {
			case LeftToRight:
				return Vector{X: p.Y, Y: p.X}
			case RightToLeft:
				return Vector{X: lo.Y + hi.Y - p.Y, Y: p.X}
			case BottomToTop:
				return Vector{X: p.X, Y: lo.Y + hi.Y - p.Y}
			}
			return p
		}
		for _, node := range graphdef.Nodes {
			node.Center = transform(node.Center)
		}
		for _, edge := range edges {
			for i, p := range edge.Path {
				edge.Path[i] = transform(p)
			}
			edge.LabelPos = transform(edge.LabelPos)
		}

		for _, cluster := range graphdef.Clusters {
			a, b := transform(cluster.TopLeft), transform(cluster.BottomRight)
			cluster.TopLeft = Vector{min(a.X, b.X), min(a.Y, b.Y)}
			cluster.BottomRight = Vector{max(a.X, b.X), max(a.Y, b.Y)}
		}
	}()

	// the components share it, see lgraph.merged
	graphdef.merged = map[*ledge][2]int{}
	left := Length(0)
	for _, component := range components(graphdef) {
		hierarchicalComponent(component, opts)
		_, size := component.Bounds()
		shift := Vector{X: left}
		for _, node := range component.Nodes {
			node.Center = node.Center.Add(shift)
		}
		for _, edge := range uniqueEdges(component.Edges) {
			for i, p := range edge.Path {
				edge.Path[i] = p.Add(shift)
			}
			edge.LabelPos = edge.LabelPos.Add(shift)
		}

		for _, cluster := range component.Clusters {
			cluster.TopLeft = cluster.TopLeft.Add(shift)
			cluster.BottomRight = cluster.BottomRight.Add(shift)
		}
		left += size.X + 2*graphdef.NodePadding
	}
}

// uniqueEdges returns edges without repeats of the same edge
func uniqueEdges(edges []*ledge) []*ledge {
	seen := make(map[*ledge]bool, len(edges))
	return slices.DeleteFunc(slices.Clone(edges), func(edge *ledge) bool {
		repeat := seen[edge]
		seen[edge] = true
		return repeat
	})
}

// components splits the graph into connected components, each a Graph
// sharing the original nodes, edges and settings. Components are laid out
// independently and then placed side by side.
func components(graphdef *lgraph) []*lgraph {
	index := make(map[*lnode]int, len(graphdef.Nodes))
	for i, node := range graphdef.Nodes {
		index[node] = i
	}
	parent := make([]int, len(graphdef.Nodes))
	for i := range parent {
		parent[i] = i
	}
	findIndex := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]] // path halving
			i = parent[i]
		}
		return i
	}

	find := func(n *lnode) *lnode { return graphdef.Nodes[findIndex(index[n])] }
	union := func(a, b *lnode) { parent[findIndex(index[a])] = findIndex(index[b]) }
	for _, edge := range graphdef.Edges {
		union(edge.From, edge.To)
	}
	for _, group := range graphdef.SameRank {
		for _, node := range group[1:] {
			union(group[0], node)
		}
	}
	for _, cluster := range graphdef.Clusters {
		for _, node := range cluster.Nodes[1:] {
			union(cluster.Nodes[0], node)
		}
	}

	// min/max pinned nodes share a rank, treat them as connected
	for _, pinned := range [][]*lnode{graphdef.MinRank, graphdef.MaxRank} {
		for _, node := range pinned {
			union(pinned[0], node)
		}
	}

	byRoot := map[*lnode]*lgraph{}
	var result []*lgraph
	sub := func(node *lnode) *lgraph {
		root := find(node)
		graph := byRoot[root]
		if graph == nil {
			part := *graphdef
			part.Nodes = nil
			part.Edges = nil
			part.SameRank = nil
			part.MinRank = nil
			part.MaxRank = nil
			part.Clusters = nil
			graph = &part
			byRoot[root] = graph
			result = append(result, graph)
		}
		return graph
	}

	for _, node := range graphdef.Nodes {
		g := sub(node)
		g.Nodes = append(g.Nodes, node)
	}
	for _, edge := range graphdef.Edges {
		g := sub(edge.From)
		g.Edges = append(g.Edges, edge)
	}
	for _, group := range graphdef.SameRank {
		g := sub(group[0])
		g.SameRank = append(g.SameRank, group)
	}
	for _, node := range graphdef.MinRank {
		g := sub(node)
		g.MinRank = append(g.MinRank, node)
	}
	for _, node := range graphdef.MaxRank {
		g := sub(node)
		g.MaxRank = append(g.MaxRank, node)
	}
	for _, cluster := range graphdef.Clusters {
		if len(cluster.Nodes) == 0 {
			continue
		}
		g := sub(cluster.Nodes[0])
		g.Clusters = append(g.Clusters, cluster)
	}

	return result
}

// hierComponent is the state shared by the stages that lay out one
// connected graph, see hierarchicalComponent
type hierComponent struct {
	graphdef *lgraph
	opts     Options
	graph    *hier.Graph
	nodes    map[*lnode]hier.ID
	reverse  map[hier.ID]*lnode

	// nodes with self-loops need room on their right for the loop and
	// its label
	loopWidth, loopHeight Length
	loopExtra             map[*lnode]Length
	loopLeft              map[*lnode]Length // loops with ports may also pass the left side
	// with packed edge ends, the first end of a node is where its
	// edges line up, see packed
	pack bool

	clusters map[*lcluster]*hier.Cluster
	// how far the box of a sideways cluster reaches past its first and
	// last ranks for its label, see reserveClusterLabels
	labelReach map[*hier.Cluster]float32
	// the part of labelReach a box reaches past its first rank, the rest
	// past its last; half when missing
	labelUp   map[*hier.Cluster]float32
	labelNode map[*hier.Node][]*ledge // the labels the middle virtual node of an edge carries
	parallel  map[*ledge]int          // which of the parallel hierarchical edges an edge runs as, see build
	added     map[[2]hier.ID]int      // how many hierarchical edges build added by (src, dst)
	flatBelow map[*lnode]Length       // room below a node for the labels of edges along its rank
	flatLead  map[[2]hier.ID]bool     // the way edges along a rank to feedback loops lead, see placeFeedback
	bands     []feedbackBand          // the feedback loops, see placeFeedback
	hangs     [][2]*hier.Node         // parts that rank before a node, see hangBefore
	align     hier.Align

	// buffers that route fills again on every call, see route
	byRank    [][]*lnode
	edgePaths map[*hier.Edge]Path
	pathBlock Path
}

// hierarchicalComponent lays out one connected graph top to bottom,
// placing it to the right of whatever the previous components occupy.
func hierarchicalComponent(graphdef *lgraph, opts Options) {
	c := newHierComponent(graphdef, opts)
	c.build()
	c.rank()
	c.addClusters()
	c.fieldPorts()
	c.order()
	c.reserveEnds()
	c.reserveLanes()
	c.reserveFlatLabels()
	c.sizeNodes()
	c.reserveClusterLabels()
	c.position()
	if graphdef.ForText && graphdef.Splines == SplinesOrtho && c.align == hier.Balanced {
		c.route()
		straightenNodes(c.graph, graphdef, c.route)
	}
	c.finish()
}

// newHierComponent returns the state for laying out graphdef, with the
// room that self-loops need
func newHierComponent(graphdef *lgraph, opts Options) *hierComponent {
	c := &hierComponent{
		graphdef:  graphdef,
		opts:      opts,
		nodes:     map[*lnode]hier.ID{},
		reverse:   map[hier.ID]*lnode{},
		loopExtra: map[*lnode]Length{},
		loopLeft:  map[*lnode]Length{},
		pack:      graphdef.PackEdgeEnds && graphdef.Splines == SplinesOrtho,
		clusters:  map[*lcluster]*hier.Cluster{},
		labelNode: map[*hier.Node][]*ledge{},
		parallel:  map[*ledge]int{},
		flatBelow: map[*lnode]Length{},
	}
	c.loopWidth = max(graphdef.NodePadding, 2*graphdef.EdgePadding)
	c.loopHeight = min(c.loopWidth, graphdef.RowPadding)
	for _, edge := range graphdef.Edges {
		if edge.loop() {
			extra := c.loopWidth
			if edge.Label != "" {
				extra += graphdef.EdgePadding + 2*edge.LabelRadius.X
			}
			c.loopExtra[edge.From] = max(c.loopExtra[edge.From], extra)
			if edge.ported() {
				c.loopLeft[edge.From] = max(c.loopLeft[edge.From], extra)
			}
		}
	}

	return c
}

// loopShift returns how far left of the center of its widened box a node
// widened for loops sits
func (c *hierComponent) loopShift(node *lnode) Length {
	return -(c.loopExtra[node] - c.loopLeft[node]) / 2
}

// packed returns where the edges of a node line up with packed edge ends,
// this far from its center: an edge padding inside its innermost outline
func (c *hierComponent) packed(node *lnode) Length {
	if !c.pack || node.Shape == PointShape {
		return 0
	}
	return min(0, c.graphdef.EdgePadding+outlines(node)-node.Radius.X)
}

// labelSpan returns the length of the box side along a cluster's label
func (c *hierComponent) labelSpan(cluster *lcluster) Length {
	return 2 * (c.graphdef.textRadius(cluster.Label, "", c.graphdef.FontSize).X + c.graphdef.EdgePadding)
}

// labelRow returns the height of the row a cluster's label takes under its
// top; sideways the label runs along the ranks instead, see labelSpan. In
// text a cluster without a label has a row as tall too, as text draws the
// top on the line above the first node, which leaves no row for the
// arrowheads of edges coming in otherwise
func (c *hierComponent) labelRow(cluster *lcluster) Length {
	label := cluster.Label
	switch {
	case c.graphdef.RankDir.Sideways(), label == "" && !c.graphdef.ForText:
		return 0
	case label == "":
		label = " "
	}

	return 2 * c.graphdef.textRadius(label, "", c.graphdef.FontSize).Y
}

// outlines returns the room the extra outlines of a node take
func outlines(node *lnode) Length { return Length(max(node.Peripheries-1, 0)) * peripheryGap }

// endSpacing is the least distance between the ends of edges along a
// node's side, see spreadEnds
const endSpacing Length = 9 * Point

// unorderedPair returns a and b in increasing order
func unorderedPair(a, b hier.ID) [2]hier.ID {
	if a > b {
		a, b = b, a
	}
	return [2]hier.ID{a, b}
}

// build constructs the hierarchical graph with its rank constraints
func (c *hierComponent) build() {
	c.graph = &hier.Graph{}
	for _, nodedef := range c.graphdef.Nodes {
		node := c.graph.AddNode()
		c.nodes[nodedef] = node.ID
		c.reverse[node.ID] = nodedef
		node.Label = nodedef.ID
	}

	// parallel edges with the same ends share one hierarchical edge,
	// which weighs as much as all of them, so that ordering keeps the
	// others off the bundle; the longest wins. Edges to other ports of
	// the nodes keep their own, which find their ports, see fieldPorts.
	type ends struct {
		from, to           *lnode
		fromField, toField string
		fromPort, toPort   Compass
	}
	seen := map[ends]int{} // the parallel edge of the first with those ends
	added := map[[2]hier.ID]int{}
	c.added = added
	drawn := map[[2]hier.ID]bool{}
	for _, edge := range c.graphdef.Edges {
		from, to := c.hends(edge)
		if pair := [2]hier.ID{from.ID, to.ID}; edge.Invisible && !drawn[pair] {
			if c.graph.Unseen == nil {
				c.graph.Unseen = map[[2]hier.ID]bool{}
			}
			c.graph.Unseen[pair] = true
		} else {
			drawn[pair] = true
			delete(c.graph.Unseen, pair)
		}
		k := ends{edge.From, edge.To, edge.FromField, edge.ToField, edge.FromPort, edge.ToPort}
		if n, ok := seen[k]; ok {
			c.parallel[edge] = n
			c.graph.SetWeight(from, to, c.graph.Weight(from, to)+float32(edge.Weight))
			c.graph.SetMinLen(from, to, max(int32(edge.MinLen), c.graph.MinLen(from, to)))
			continue
		}
		pair := [2]hier.ID{from.ID, to.ID}
		seen[k] = added[pair]
		c.parallel[edge] = added[pair]
		added[pair]++
		if slices.Contains(from.Out, to) {
			c.graph.AddEdge(from, to) // weighs as the first
		} else {
			c.graph.AddWeightedEdge(from, to, float32(edge.Weight))
		}
		c.graph.SetMinLen(from, to, max(int32(edge.MinLen), c.graph.MinLen(from, to)))
	}

	// edges whose ends are pinned to the sides facing back up the ranks
	// run up them, see sidePull
	pull := map[[2]hier.ID]int{}
	for _, edge := range c.graphdef.Edges {
		if p := edge.sidePull(); p != 0 && !edge.loop() {
			from, to := c.hends(edge)
			pull[[2]hier.ID{from.ID, to.ID}] += p
		}
	}
	for pair, p := range pull {
		if p < 0 {
			if c.graph.Backward == nil {
				c.graph.Backward = map[[2]hier.ID]bool{}
			}
			c.graph.Backward[pair] = true
		}
	}

	if c.graphdef.Splines == SplinesOrtho {
		c.placeFeedback()
	}

	for _, nodedef := range c.graphdef.MinRank {
		c.graph.MinRank.Append(c.hnode(nodedef))
	}
	for _, nodedef := range c.graphdef.MaxRank {
		c.graph.MaxRank.Append(c.hnode(nodedef))
	}
	for _, group := range c.graphdef.SameRank {
		var members hier.Nodes
		for _, nodedef := range group {
			members = append(members, c.hnode(nodedef))
		}
		c.graph.SameRank = append(c.graph.SameRank, members)
	}
	c.hangBefore()
}

// hangBefore ranks a part that hangs from a net, see hangingPort, before
// the node that doesn't turn that the net leads to from the node its edge
// comes from, when that one doesn't turn either: the part hangs off the
// wire between them, as a pull-up off the line from a net label to a
// chip, rather than a rank past the label, among the wires that leave
// the chip. The edges that keep it there only rank, see rank.
func (c *hierComponent) hangBefore() {
	leads := map[*lnode]map[string]*lnode{}
	fields := map[*lnode][]string{} // see hangingPort
	for _, edge := range c.graphdef.Edges {
		if edge.loop() {
			continue
		}
		fields[edge.From] = append(fields[edge.From], edge.FromField)
		fields[edge.To] = append(fields[edge.To], edge.ToField)
		if netEdge(&edge.Edge) && edge.To.Turns == 0 && edge.ToField != "" {
			if leads[edge.From] == nil {
				leads[edge.From] = map[string]*lnode{}
			}
			leads[edge.From][edge.Net] = edge.To
		}
	}
	for _, edge := range c.graphdef.Edges {
		to := leads[edge.From][edge.Net]
		if !netEdge(&edge.Edge) || edge.From.Turns != 0 || edge.To.Turns == 0 || to == nil {
			continue
		}
		if hangingPort(&c.graphdef.Graph, edge.To.def, fields[edge.To]) == "" {
			continue
		}
		c.hangs = append(c.hangs, [2]*hier.Node{c.hnode(edge.To), c.hnode(to)})
	}
}

// rank removes cycles, assigns nodes to ranks and adds virtual nodes
// along the edges that cross ranks
func (c *hierComponent) rank() {
	// parts that hang rank before a node, see hangBefore, by edges that
	// cost nothing and go after ranking
	c.hangs = slices.DeleteFunc(c.hangs, func(h [2]*hier.Node) bool {
		return slices.Contains(h[0].Out, h[1]) || slices.Contains(h[1].Out, h[0])
	})
	for _, h := range c.hangs {
		c.graph.AddWeightedEdge(h[0], h[1], 0)
	}

	// remove cycles
	hier.Decycle(c.graph)

	// assign nodes to ranks
	hier.RankWith(c.graph, !c.opts.NoRankBalance)
	for _, h := range c.hangs {
		for _, e := range [][2]*hier.Node{h, {h[1], h[0]}} {
			if slices.Contains(e[0].Out, e[1]) {
				e[0].Out.Remove(e[1])
				e[1].In.Remove(e[0])
				c.graph.SetWeight(e[0], e[1], 1)
			}
		}
	}
	c.leadFeedback()

	// labeled edges need a virtual node to hang the label on; doubling the
	// ranks guarantees every edge has one in the middle
	if slices.ContainsFunc(c.graphdef.Edges, func(edge *ledge) bool { return edge.Label != "" && !edge.loop() }) {
		hier.DoubleRanks(c.graph)
	}

	for _, edge := range c.graphdef.Edges {
		edge.flat = c.hnode(edge.From).Rank == c.hnode(edge.To).Rank
	}

	c.unmergeReversed()

	// create virtual nodes
	hier.AddVirtuals(c.graph)
	hier.TraceEdges(c.graph)
}

// unmergeReversed gives the edges that decycling merged back their own
// chains: an edge reversed to break a cycle merges into the edges the
// other way between its nodes, but it starts and ends elsewhere on them,
// at its own fields, so it runs and is ordered on its own; parallel edges
// to different fields likewise. The reversed come after the others, see
// hierEdge.
func (c *hierComponent) unmergeReversed() {
	for _, src := range c.graph.Nodes {
		for _, dst := range slices.Clone(src.Out) {
			want := c.added[[2]hier.ID{src.ID, dst.ID}] + c.added[[2]hier.ID{dst.ID, src.ID}]
			for have := countOf(src.Out, dst); have < want; have++ {
				c.graph.AddEdge(src, dst)
			}
		}
	}
}

// countOf returns how many times node is in nodes
func countOf(nodes hier.Nodes, node *hier.Node) int {
	n := 0
	for _, x := range nodes {
		if x == node {
			n++
		}
	}
	return n
}

// hnode returns the hierarchical node of node
func (c *hierComponent) hnode(node *lnode) *hier.Node { return c.graph.Nodes[c.nodes[node]] }

// hends returns the hierarchical nodes at the ends of edge
func (c *hierComponent) hends(edge *ledge) (from, to *hier.Node) {
	return c.hnode(edge.From), c.hnode(edge.To)
}

// besideOnRank reports whether a and b are next to each other on a rank
func besideOnRank(a, b *hier.Node) bool {
	return a.Rank == b.Rank && posApart(a, b) == 1
}

// posApart returns how many places apart a and b are on their ranks
func posApart(a, b *hier.Node) int {
	return max(a.Pos-b.Pos, b.Pos-a.Pos)
}

// hierEdge returns the hierarchical edge that edge runs as, and whether
// it runs backward, see hier.Graph.EdgeBetween
func (c *hierComponent) hierEdge(edge *ledge) (*hier.Edge, bool) {
	from, to := c.hends(edge)
	e, reversed := c.graph.EdgeBetween(from, to, c.parallel[edge])
	if reversed {
		// after the edges that run the other way, see unmergeReversed
		e, _ = c.graph.EdgeBetween(from, to, c.added[[2]hier.ID{to.ID, from.ID}]+c.parallel[edge])
	}
	return e, reversed
}

// addClusters adds the borders of the clusters
func (c *hierComponent) addClusters() {
	for _, clusterdef := range c.graphdef.Clusters {
		cluster := &hier.Cluster{}
		if clusterdef.Label != "" && !c.graphdef.RankDir.Sideways() {
			// room for the label across the top, with padding beside it;
			// sideways the label runs along the ranks, see labelSpan
			// across the borders, which the box keeps half of
			cluster.MinWidth = float32(c.labelSpan(clusterdef) + c.graphdef.EdgePadding)
		}
		for _, nodedef := range clusterdef.Nodes {
			cluster.Members.Append(c.hnode(nodedef))
		}
		c.clusters[clusterdef] = cluster
		c.graph.Clusters = append(c.graph.Clusters, cluster)
	}

	for clusterdef, cluster := range c.clusters {
		cluster.Parent = c.clusters[clusterdef.Parent]
	}
	hier.AddClusterBorders(c.graph)
}

// order orders the nodes in ranks, finds the middle virtual node of every
// labeled edge, which carries the labels, and merges edges
func (c *hierComponent) order() {
	c.graph.ShiftClusters = c.graphdef.Splines != SplinesOrtho
	hier.OrderRanksN(c.graph, c.opts.OrderIterations, c.opts.OrderGroups)

	// the middle virtual node of every labeled edge carries its labels
	for _, edge := range c.graphdef.Edges {
		if edge.Label == "" || edge.loop() {
			continue
		}
		if e, _ := c.hierEdge(edge); e != nil && len(e.Chain) > 0 {
			mid := e.Chain[len(e.Chain)/2]
			c.labelNode[mid] = append(c.labelNode[mid], edge)
		}
	}

	if c.graphdef.MergeEdges && c.graphdef.Splines == SplinesOrtho {
		// the edges of nets run as trees instead, see netStars
		others := slices.DeleteFunc(slices.Clone(c.graphdef.Edges), func(edge *ledge) bool { return edge.Net != "" })
		mergeEdges(c.graphdef.merged, others, func(node *lnode) int { return c.hnode(node).Rank })
	}
	if c.graphdef.Splines == SplinesOrtho {
		c.netStars()
	}
}

// reserveEnds widens nodes for their edge ends, which need room on each
// side of a node: packed ends an edge padding apart, from an edge padding
// in; for text, a cell each; otherwise endSpacing apart, as spreadEnds
// spreads them, so that a node with many edges has a side long enough
// for them all (Rüegg et al., "Size- and Port-Aware Horizontal Node
// Coordinate Assignment", 2015)
func (c *hierComponent) reserveEnds() {
	step := endSpacing / 2
	switch {
	case c.pack:
		step = c.graphdef.EdgePadding / 2
	case c.graphdef.ForText:
		step = c.graphdef.cellWidth() / 2
	}
	ends := map[*lnode][2]int{} // above and below, by rank
	// merged ends take one end a group
	type slot struct {
		node  *lnode
		below bool
		group int
	}
	counted := map[slot]bool{}
	count := func(tally map[*lnode][2]int, node *lnode, below bool, group int) {
		k := slot{node, below, group}
		if group != 0 && counted[k] {
			return
		}
		counted[k] = true
		// above, or before, at 0 and below, or after, at 1
		e := tally[node]
		if below {
			e[1]++
		} else {
			e[0]++
		}
		tally[node] = e
	}

	// sideways in text, flat edges leave along the top and bottom of
	// the drawing, which are the sides of the frame here; they need a
	// cell each across the frame, as ends between ranks do along it
	flat := map[*lnode][2]int{} // before and after along the rank
	for _, edge := range c.graphdef.Edges {
		from, to := c.hends(edge)
		// in text, ends at ports, and of loops, need a cell each on
		// their side too
		for i, end := range []struct {
			node *lnode
			port Compass
		}{{edge.From, edge.FromPort}, {edge.To, edge.ToPort}} {
			if !c.graphdef.ForText {
				break
			}
			port := end.port // in the rank frame already, see hierarchical
			if edge.loop() && port == CompassAuto {
				port = East // see loopPath
			}
			group := c.graphdef.merged[edge][i]
			switch port {
			case North, NorthEast, NorthWest:
				count(ends, end.node, false, group)
			case South, SouthEast, SouthWest:
				count(ends, end.node, true, group)
			case West:
				count(flat, end.node, false, group)
			case East:
				count(flat, end.node, true, group)
			}
		}
		if from.Rank == to.Rank {
			if c.graphdef.ForText && c.pack && !edge.loop() {
				count(flat, edge.From, from.Pos < to.Pos, c.graphdef.mergeGroup(edge, true))
				count(flat, edge.To, to.Pos < from.Pos, c.graphdef.mergeGroup(edge, false))
			}
			continue // loops and flat edges leave sideways
		}
		below := from.Rank < to.Rank
		if edge.FromPort == CompassAuto {
			count(ends, edge.From, below, c.graphdef.mergeGroup(edge, true))
		}
		if edge.ToPort == CompassAuto {
			count(ends, edge.To, !below, c.graphdef.mergeGroup(edge, false))
		}
	}

	for node, e := range flat {
		if node.Shape == PointShape {
			continue
		}

		// a line each across the frame, a column sideways
		node.reserveHalfHeight(Length(max(e[0], e[1])+1) * c.graphdef.cell().Y / 2)
	}

	for node, e := range ends {
		if node.Shape == PointShape || len(node.Ports) > 0 {
			continue // edges meet at the dot; ports stay where they are
		}
		grow := Length(max(e[0], e[1])+1)*step + outlines(node) - node.Radius.X
		if !c.pack && !c.graphdef.ForText {
			// at most twice as wide: past that ends crowd rather
			// than the node dwarf its neighbors; packed ends and text
			// need their room to draw
			grow = min(grow, node.Radius.X)
		}
		if grow <= 0 {
			continue
		}
		pad := Vector{X: grow}
		if node.Shape == Circle || node.Shape == Square {
			pad.Y = grow
		}
		node.Radius = node.Radius.Add(pad)
		node.pad = node.pad.Add(pad)
	}
}

// reserveLanes makes room across the rank for edges along it between
// the same nodes, which run side by side, see assignPaths
func (c *hierComponent) reserveLanes() {
	lanes := map[[2]hier.ID]int{}
	for _, edge := range c.graphdef.Edges {
		from, to := c.hends(edge)
		if !edge.loop() && from.Rank == to.Rank {
			lanes[unorderedPair(from.ID, to.ID)]++
		}
	}

	spacing := c.laneSpacing()
	for pair, n := range lanes {
		if n < 2 {
			continue
		}
		for _, id := range pair {
			node := c.reverse[id]
			if node.Shape == PointShape {
				continue
			}
			need := Length(n+1)*spacing/2 + outlines(node)
			if c.graphdef.ForText {
				need += spacing / 2 // a cell to spare, which rounding can take
				if c.graphdef.RankDir.Sideways() && node.Shape == Octagon {
					need += spacing // past the slanted corners on the top and bottom
				}
			}
			node.reserveHalfHeight(need)
		}
	}
}

// laneSpacing is how far apart edges along a rank between the same nodes
// run, side by side across the rank
func (c *hierComponent) laneSpacing() Length {
	if !c.graphdef.ForText {
		return 2 * c.graphdef.EdgePadding
	}
	return c.graphdef.cell().Y // a line apart, a column sideways
}

// reserveFlatLabels makes room for the label of an edge between neighbors
// on a rank: between them, on the right of the left one as for loops, and
// beside the edge within the rank, which it may be taller than, see
// placeFlatLabels
func (c *hierComponent) reserveFlatLabels() {
	for _, edge := range c.graphdef.Edges {
		from, to := c.hends(edge)
		if edge.Label == "" || edge.loop() || !besideOnRank(from, to) {
			continue
		}
		left := edge.From
		if to.Pos < from.Pos {
			left = edge.To
		}

		// neighbors are already two node paddings apart
		c.loopExtra[left] += max(0, 2*(edge.LabelRadius.X+c.graphdef.EdgePadding-c.graphdef.NodePadding))
		below := c.graphdef.EdgePadding + 2*edge.LabelRadius.Y
		c.flatBelow[edge.From] = max(c.flatBelow[edge.From], below)
		c.flatBelow[edge.To] = max(c.flatBelow[edge.To], below)
	}
}

// sizeNodes assigns the sizes of the hierarchical nodes
func (c *hierComponent) sizeNodes() {
	defer c.widenParallel()
	for id, node := range c.graph.Nodes {
		if node.Virtual {
			node.Radius.X = float32(c.graphdef.EdgePadding)
			if c.graphdef.Splines == SplinesOrtho && !c.graphdef.ForText {
				// edges running down side by side a track apart
				node.Radius.X = float32(c.graphdef.trackSpace() / 2)
			}
			node.Radius.Y = float32(c.graphdef.EdgePadding)
			if edges, ok := c.labelNode[node]; ok {
				var width, height Length
				for _, edge := range edges {
					width = max(width, edge.LabelRadius.X)
					height += edge.LabelRadius.Y
				}
				node.Radius.X += float32(width + c.graphdef.EdgePadding)
				node.Radius.Y = float32(height + c.graphdef.EdgePadding)
				// the edge passes on one side, the labels stack on the
				// other, see labelSide
				node.Anchor = -labelSide(c.graphdef.RankDir) * (node.Radius.X - float32(c.graphdef.EdgePadding))
				node.Carrier = true
			}
			continue
		}

		nodedef := c.reverse[hier.ID(id)]
		node.Radius.X = float32(nodedef.Radius.X + c.graphdef.NodePadding)
		// room for loops on the right, and the left with ports: the box
		// grows by both, and the node sits left of the box center by the
		// difference, where its edges line up with the neighbors
		node.Radius.X += float32((c.loopExtra[nodedef] + c.loopLeft[nodedef]) / 2)
		node.Anchor = float32(c.loopShift(nodedef) + c.packed(nodedef))
		if c.pack && nodedef.Shape != PointShape {
			// see the slots of packed ends in orthoEdges
			node.EndRoom = float32(2 * (nodedef.Radius.X - min(c.graphdef.EdgePadding, nodedef.Radius.X)))
		}
		node.Radius.Y = float32(max(nodedef.Radius.Y, c.flatBelow[nodedef]) + c.graphdef.RowPadding)
	}
}

// widenParallel widens the virtual nodes of the edges between the same
// two nodes, which share them, by as far as assignPaths spreads the edges
// apart, so that positioning keeps the other edges clear of them
func (c *hierComponent) widenParallel() {
	pairs := map[[2]hier.ID]int{}
	for _, edge := range c.graphdef.Edges {
		if !edge.loop() {
			pairs[unorderedPair(c.nodes[edge.From], c.nodes[edge.To])]++
		}
	}
	for _, source := range c.graph.Nodes {
		if source.Virtual {
			continue
		}
		for _, out := range source.Out {
			target := out.ChainEnd()
			n := pairs[unorderedPair(source.ID, target.ID)]
			if n <= 1 {
				continue
			}
			for v := range out.Chain() {
				v.Radius.X += float32(Length(n-1) * c.graphdef.EdgePadding)
			}
		}
	}
}

// reserveClusterLabels reserves room for the cluster box lines and the
// label strip by making the cluster's first and last border nodes taller
// than their ranks; outer clusters first so nested boxes stack
func (c *hierComponent) reserveClusterLabels() {
	// half returns the largest half height of the nodes on rank
	half := func(rank int) float32 {
		h := float32(0)
		for _, node := range c.graph.ByRank[rank] {
			h = max(h, node.Radius.Y)
		}
		return h
	}
	grow := func(borders []*hier.Node, rank int, extra float32) {
		h := half(rank)
		for _, node := range borders {
			node.Radius.Y = h + extra
		}
	}

	// span returns how far the box of a cluster will reach along the
	// ranks: ranks are stacked their half heights apart, and the box spans
	// its members, see the cluster boxes below
	span := func(clusterdef *lcluster, cluster *hier.Cluster) Length {
		center := map[int]float32{cluster.MinRank: 0}
		for rank := cluster.MinRank + 1; rank <= cluster.MaxRank; rank++ {
			center[rank] = center[rank-1] + half(rank-1) + half(rank)
		}
		top, bottom := float32(math.Inf(1)), float32(math.Inf(-1))
		for _, nodedef := range clusterdef.Nodes {
			rank := c.hnode(nodedef).Rank
			top = min(top, center[rank]-float32(nodedef.Radius.Y))
			bottom = max(bottom, center[rank]+float32(nodedef.Radius.Y))
		}
		return Length(bottom-top) + c.graphdef.RowPadding
	}

	for _, clusterdef := range c.graphdef.Clusters {
		cluster := c.clusters[clusterdef]
		pad := float32(c.graphdef.RowPadding / 2)
		top, bottom := pad, pad
		top += float32(c.labelRow(clusterdef))
		if clusterdef.Label != "" && c.graphdef.RankDir.Sideways() {
			// the label runs along the ranks: the box reaches as far on
			// both sides, into the ranks next to it where they leave room,
			// see clearClusterLabels
			if short := float32(max(0, c.labelSpan(clusterdef)-span(clusterdef, cluster))) / 2; short > 0 {
				if c.labelReach == nil {
					c.labelReach = map[*hier.Cluster]float32{}
				}
				c.labelReach[cluster] = short
			}
		}
		last := len(cluster.Left) - 1
		grow([]*hier.Node{cluster.Left[0], cluster.Right[0]}, cluster.MinRank, top)
		grow([]*hier.Node{cluster.Left[last], cluster.Right[last]}, cluster.MaxRank, bottom)
	}
}

// position positions the nodes in their ranks
func (c *hierComponent) position() {
	c.align = map[Align]hier.Align{AlignBalanced: hier.Balanced, AlignLeft: hier.Left, AlignRight: hier.Right}[c.opts.Align]
	if c.pack && !c.graphdef.MergeEdges {
		// see the slots of packed ends in orthoEdges; merged ends share one
		c.graph.EndGap = float32(c.graphdef.EdgePadding)
		if c.graphdef.Splines == SplinesOrtho && !c.graphdef.ForText {
			c.graph.EndGap = float32(c.graphdef.trackSpace())
		}
	}
	c.graph.AlignPorts = c.graphdef.Splines == SplinesOrtho && !c.graphdef.ForText
	if c.graphdef.ForText && c.graphdef.MergeEdges {
		// a cell between the fans of different nodes, as merged edges
		// center a node's children on it
		c.graph.FamilyGap = float32(c.graphdef.cell().X)
	}
	if c.graphdef.ForText {
		// a row or column for the run of an edge along a rank, and one for
		// its arrowhead, beyond the padding of the nodes
		c.graph.FlatGap = float32(2 * c.graphdef.cell().X)
	}
	if c.graphdef.Splines == SplinesOrtho || c.graphdef.ForText {
		c.reserveSides()
	}
	c.graph.Ortho, c.graph.CenterFans = c.graphdef.Splines == SplinesOrtho, c.graphdef.MergeEdges
	hier.Position(c.graph, c.align)
	c.clearClusterLabels()
	if c.graphdef.Splines != SplinesOrtho && !c.graphdef.ForText {
		c.steepenRanks()
	}
}

// reserveSides keeps nodes with ends at ports on the sides along the rank
// further from their neighbors, for the tracks the ends step out on: a
// row or column each in text and one more beside the next node, a track
// each otherwise, see stepOut. Ends on the top or bottom facing away from
// the other end go around the node, on a side positioning decides, see
// aroundNode, so they take a track on both.
func (c *hierComponent) reserveSides() {
	type pin struct {
		node  *lnode
		field string
		port  Compass
	}
	ends := map[hier.ID][2]int{}
	seen := map[pin]bool{}
	for _, edge := range c.graphdef.Edges {
		if edge.loop() {
			continue // loops have room of their own, see loopShift
		}
		from, to := c.hnode(edge.From).Rank, c.hnode(edge.To).Rank
		for _, end := range []struct {
			node  *lnode
			field string
			port  Compass
			ahead int // how the other end's rank lies from this one's
		}{{edge.From, edge.FromField, edge.FromPort, to - from}, {edge.To, edge.ToField, edge.ToPort, from - to}} {
			// outside text the ends at a pin share a track
			if k := (pin{end.node, end.field, end.port}); !c.graphdef.ForText {
				if seen[k] {
					continue
				}
				seen[k] = true
			}
			id := c.nodes[end.node]
			e := ends[id]
			switch end.port {
			case West:
				e[0]++
			case East:
				e[1]++
			case North, NorthEast, NorthWest:
				if end.ahead > 0 {
					e[0]++
					e[1]++
				}
			case South, SouthEast, SouthWest:
				if end.ahead < 0 {
					e[0]++
					e[1]++
				}
			}
			ends[id] = e
		}
	}

	for id, e := range ends {
		room := [2]float32{}
		for side, n := range e {
			switch {
			case n == 0:
			case c.graphdef.ForText:
				room[side] = float32(n+1) * float32(c.graphdef.cell().X)
			default:
				// the tracks past the node padding, which the first
				// takes, and the run around the node, see aroundNode
				room[side] = float32(Length(n) * c.graphdef.trackSpace())
			}
		}
		if room != [2]float32{} {
			if c.graph.Room == nil {
				c.graph.Room = map[hier.ID][2]float32{}
			}
			c.graph.Room[id] = room
		}
	}
}

// steepenRanks moves ranks apart where the edges between them run too
// flat to tell apart where they fan out of a node, as a taller box would
// space them: every edge between neighboring ranks rises at least tan 25°
// over its run, but no rank moves more than two lines further, which
// keeps wide fans from stretching the drawing, or eight where edges
// cross between the ranks, to cross at crossAngle (shallow angles between
// edges are hard to tell apart, see Huang et al., "Effects of Crossing
// Angles", 2008)
func (c *hierComponent) steepenRanks() {
	const steepness = 0.47
	most := float32(2 * c.graphdef.LineHeight)
	crossMost := float32(8 * c.graphdef.LineHeight)
	// hierarchical rows reach their padding; the gap is between boxes
	half := func(node *hier.Node) float32 {
		if node.Virtual {
			return 0
		}
		return float32(c.reverse[node.ID].Radius.Y)
	}
	type segment struct{ from, dx, gap float32 }
	var segments []segment
	shift := float32(0)
	for r := 1; r < len(c.graph.ByRank); r++ {
		need := float32(0)
		segments = segments[:0]
		for _, v := range c.graph.ByRank[r] {
			v.Center.Y += shift
			for _, u := range v.In {
				gap := (v.Center.Y - half(v)) - (u.Center.Y + half(u))
				dx := v.Center.X + v.Anchor - u.Center.X - u.Anchor
				// float32 rounds the product, blocking FMA fusion on arm64
				need = max(need, float32(steepness*max(dx, -dx))-gap)
				segments = append(segments, segment{u.Center.X + u.Anchor, dx, gap})
			}
		}
		need = min(need, most)
		// every pair of segments; a sweep over the rank order if wide
		// ranks make this slow
		for i, a := range segments {
			for _, b := range segments[i+1:] {
				if (a.from-b.from)*(a.from+a.dx-b.from-b.dx) < 0 {
					need = max(need, steeperCrossing(a.dx, a.gap, b.dx, b.gap, need, crossMost))
				}
			}
		}
		shift += need
		for _, v := range c.graph.ByRank[r] {
			v.Center.Y += need
		}
	}
}

// crossAngle is the angle under which crossings read as shallow, see
// Huang et al., "Larger crossing angles make graphs easier to read", 2014
const crossAngle = 30 * math.Pi / 180

// steeperCrossing returns how much further apart, between lo and hi, two
// ranks move for segments running dx sideways over gap to cross at
// crossAngle, or lo when no such move makes them
func steeperCrossing(adx, agap, bdx, bgap, lo, hi float32) float32 {
	angle := func(extra float32) float64 {
		d := math.Abs(math.Atan2(float64(adx), float64(agap+extra)) - math.Atan2(float64(bdx), float64(bgap+extra)))
		return min(d, math.Pi-d)
	}
	if angle(lo) >= crossAngle {
		return lo
	}
	// the angle grows as the ranks move apart until the segments turn
	// alike, past a right angle or towards parallel, and then shrinks
	a, b := lo, hi
	for b-a > 0.5 {
		m1, m2 := a+(b-a)/3, b-(b-a)/3
		if angle(m1) < angle(m2) {
			a = m1
		} else {
			b = m2
		}
	}
	hi = b
	if angle(hi) < crossAngle {
		return lo
	}
	for range 16 {
		mid := (lo + hi) / 2
		if angle(mid) >= crossAngle {
			hi = mid
		} else {
			lo = mid
		}
	}
	return hi
}

// clearClusterLabels moves ranks apart where the box of a cluster, reaching
// past its first and last ranks for its label, would cover what lies in
// the ranks beside it: nodes, edges not leading into it and other
// clusters. Elsewhere the ranks stay as close as positioning put them.
func (c *hierComponent) clearClusterLabels() {
	if len(c.labelReach) == 0 {
		return
	}
	pad := float32(c.graphdef.RowPadding / 2)

	within := func(k, cluster *hier.Cluster) bool {
		for ; k != nil; k = k.Parent {
			if k == cluster {
				return true
			}
		}
		return false
	}
	// a box is an extent along the ranks and across them, and what it
	// belongs to: a node, the chain of an edge, or a cluster
	type box struct {
		lo, hi   float32 // across the ranks
		first    int     // the rank its top is relative to
		last     int     // the rank its bottom is relative to
		up, down float32 // reach above the center of first, below last
		node     *hier.Node
		cluster  *hier.Cluster
	}
	var boxes []box
	for _, node := range c.graph.Nodes {
		if node.IsBorder() {
			continue
		}
		boxes = append(boxes, box{lo: node.Center.X - node.Radius.X, hi: node.Center.X + node.Radius.X,
			first: node.Rank, last: node.Rank, up: node.Radius.Y, down: node.Radius.Y, node: node})
	}
	for _, cluster := range c.graph.Clusters {
		b := box{lo: float32(math.Inf(1)), hi: float32(math.Inf(-1)), first: cluster.MinRank, last: cluster.MaxRank, cluster: cluster}
		for i := range cluster.Left {
			b.lo = min(b.lo, cluster.Left[i].Center.X-cluster.Left[i].Radius.X/2)
			b.hi = max(b.hi, cluster.Right[i].Center.X+cluster.Right[i].Radius.X/2)
		}
		reach := c.labelReach[cluster]
		b.up = cluster.Left[0].Radius.Y + reach
		b.down = cluster.Left[len(cluster.Left)-1].Radius.Y + reach
		boxes = append(boxes, b)
	}
	// related boxes may overlap: a cluster and what is inside it, or
	// the edges leading into it
	related := func(a, b box) bool {
		if a.cluster == nil {
			a, b = b, a
		}
		if b.cluster != nil {
			return within(a.cluster, b.cluster) || within(b.cluster, a.cluster)
		}
		ends := []*hier.Node{b.node}
		if b.node.Virtual {
			first := b.node
			for first.Virtual && len(first.In) > 0 {
				first = first.In[0]
			}
			ends = []*hier.Node{first, b.node.ChainEnd()}
		}
		for _, end := range ends {
			if within(end.Cluster, a.cluster) {
				return true
			}
		}
		return false
	}

	ys := make([]float32, len(c.graph.ByRank))
	for r, nodes := range c.graph.ByRank {
		if len(nodes) > 0 {
			ys[r] = nodes[0].Center.Y
		}
	}
	apart := func(a, b box) bool { return a.hi+pad <= b.lo || b.hi+pad <= a.lo || related(a, b) }

	// a cluster reaches for its label to the side with room, rather than
	// as far both ways: how far it reaches past its first rank, t of the
	// whole 2*reach, costs what that moves the ranks apart
	c.labelUp = map[*hier.Cluster]float32{}
	for i, b := range boxes {
		reach := c.labelReach[b.cluster]
		if reach == 0 {
			continue
		}
		above, below := float32(math.Inf(-1)), float32(math.Inf(-1))
		edge0, edge1 := ys[b.first]-b.up+reach, ys[b.last]+b.down-reach // without the reach
		for _, a := range boxes {
			switch {
			case apart(a, b):
			case a.last < b.first:
				above = max(above, ys[a.last]+a.down+pad-edge0)
			case a.first > b.last:
				below = max(below, edge1+pad-(ys[a.first]-a.up))
			}
		}
		cost := func(t float32) float32 { return max(0, above+t) + max(0, below+2*reach-t) }
		best := reach
		for _, t := range []float32{0, 2 * reach, min(max(-above, 0), 2*reach), min(max(2*reach+below, 0), 2*reach)} {
			if cost(t) < cost(best) {
				best = t
			}
		}
		boxes[i].up, boxes[i].down = b.up-reach+best, b.down+reach-best
		c.labelUp[b.cluster] = best / (2 * reach)
	}

	// rank by rank, what starts there keeps below what ended before it,
	// where either is a cluster that reaches out for its label
	shift := float32(0)
	for r := range ys {
		ys[r] += shift
		need := float32(0)
		for _, b := range boxes {
			if b.first != r {
				continue
			}
			for _, a := range boxes {
				if a.last >= r || c.labelReach[a.cluster] == 0 && c.labelReach[b.cluster] == 0 || apart(a, b) {
					continue
				}
				need = max(need, ys[a.last]+a.down+pad-(ys[r]-b.up))
			}
		}
		ys[r] += need
		shift += need
		for _, node := range c.graph.ByRank[r] {
			node.Center.Y = ys[r]
		}
	}
}

// finish places the nodes, clusters, edges and labels where the
// positions in the hierarchical graph put them
func (c *hierComponent) finish() {
	c.route()
	c.placeFlatLabels()
	nudgeLabels(c.graphdef.Edges, c.graphdef.Nodes, c.graphdef.Clusters, c.graphdef.EdgePadding, 2*c.graphdef.RowPadding, nil)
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
		top -= c.labelRow(clusterdef)
		if clusterdef.Label != "" && c.graphdef.RankDir.Sideways() {
			if short := c.labelSpan(clusterdef) - (bottom - top); short > 0 {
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
	edge.Path = loopPath(edge, c.loopWidth, c.loopHeight, loops.next(edge), loops.count[edge.From])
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
	pairKey := func(edge *ledge) *hier.Edge { e, _ := c.hierEdge(edge); return e }
	// the edges that run as one hierarchical edge take lanes side by side,
	// but for the edges of a net to the same port, which run as one
	type lane struct {
		star  int
		to    *lnode
		field string
		port  Compass
	}
	laneOf := func(edge *ledge) any {
		if star := c.graphdef.stars[edge]; star != 0 {
			return lane{star, edge.To, edge.ToField, edge.ToPort}
		}
		return edge
	}
	pairCount := make(map[*hier.Edge]int, len(c.graphdef.Edges))
	lanes := map[any]int{}
	for _, edge := range c.graphdef.Edges {
		k := laneOf(edge)
		if _, ok := lanes[k]; !ok {
			lanes[k] = pairCount[pairKey(edge)]
			pairCount[pairKey(edge)]++
		}
	}
	loops := countLoops(c.graphdef.Edges)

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

		key := pairKey(edge)
		if n := pairCount[key]; n > 1 {
			k := lanes[laneOf(edge)]
			// a straight edge between neighbors along a rank
			along := len(path) == 2 && edge.flat
			spacing := 2 * c.graphdef.EdgePadding
			if along {
				spacing = c.laneSpacing()
			}
			offset := centeredOffset(k, n, spacing)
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
		if c.graphdef.Splines == SplinesOrtho && edge.flat {
			if p, turns := c.flatPortPath(edge, path[0], path[len(path)-1]); p != nil {
				path, edge.turns = p, turns
			}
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
	}
	if c.graphdef.Splines != SplinesOrtho {
		spreadWaypoints(c.graphdef.Edges, c.graphdef.Nodes, c.graphdef.EdgePadding)
		spreadEnds(c.graphdef, endSpacing)
	}
	if c.graphdef.Splines == SplinesRounded {
		clearCorners(c.graphdef.Edges, c.graphdef.Nodes, 2*c.graphdef.RowPadding, c.graphdef.EdgePadding)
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
