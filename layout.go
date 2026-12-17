package layout

import (
	"fmt"
	"slices"

	"github.com/loov/layout/internal/draw"
	"github.com/loov/layout/internal/hier"
)

const epsilon = 1e-6

// pointRadius is the default radius of a PointShape node
const pointRadius = 3 * Point

// Hierarchical lays out the graph top-down in ranks (Sugiyama style):
// cycles are broken, nodes are assigned to ranks, ordered within ranks to
// reduce crossings, positioned, and finally edge paths are computed.
//
// The graph is not modified. It fails when an edge refers to a node that
// is not part of the graph.
func Hierarchical(graph *Graph, opts Options) (*Layout, error) {
	return runLayout(graph, opts.ForText, func(g *Graph) (*Layout, error) {
		// Pick turns before lifting runs, which can move the parts.
		orient, err := turnNodes(g, opts)
		if err != nil {
			return nil, err
		}
		return layoutTurned(g, opts, orient, turnPass{lift: true})
	})
}

// runLayout omits redundant connections while laying out the graph,
// then restores the caller's edge indices.
func runLayout(graph *Graph, forText bool, layout func(*Graph) (*Layout, error)) (*Layout, error) {
	if err := graph.validate(); err != nil {
		return nil, err
	}
	trimmed, omitted := drawingEdges(graph)
	var measureErr error
	if graph.MeasureText != nil && !forText {
		// A bad measurement must not enter the rank or force calculations.
		g := *trimmed
		g.MeasureText = func(line, font string, size Length) Length {
			w := graph.MeasureText(line, font, size)
			if !fitsGeometry(w) || w < 0 {
				measureErr = fmt.Errorf("invalid measured width %v for %q", w, line)
				return 0
			}
			return w
		}
		trimmed = &g
	}
	l, err := layout(trimmed)
	if err != nil {
		return nil, err
	}
	if measureErr != nil {
		return nil, measureErr
	}
	if !forText {
		l.Graph.MeasureText = graph.MeasureText
	}
	if omitted != nil {
		l.restoreEdges(graph, omitted)
	}
	lo, hi := l.Extent()
	if !finite(lo.X, lo.Y, hi.X-lo.X, hi.Y-lo.Y) {
		return nil, fmt.Errorf("drawing bounds out of range")
	}
	for _, edge := range l.Edges {
		for _, p := range edge.Path {
			if !finite(p.X, p.Y) {
				return nil, fmt.Errorf("edge path out of range")
			}
		}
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
func layoutTurned(graph *Graph, opts Options, orient map[*Node]Orientation, pass turnPass) (*Layout, error) {
	work := newWorkGraph(graph)
	work.ForText = opts.ForText
	work.turn(orient, pass.free)
	if err := hierarchical(work, opts); err != nil {
		return nil, err
	}
	work.placeEndLabels()
	l := work.result()
	if !opts.NoCompact && work.Splines == SplinesOrtho && !work.Pinned {
		grid := pointGrid(l.Graph)
		if work.ForText {
			grid = textGrid(l.Graph)
		}
		free := opts.Ranks.free(graph)
		lo, hi := l.Extent()
		// Leave room for differences of grid coordinates in the int32 solver.
		if !fitsGeometry(2*(hi.X-lo.X)/grid.cell.X, 2*(hi.Y-lo.Y)/grid.cell.Y) {
			return nil, fmt.Errorf("drawing exceeds compaction grid")
		}
		compact(l, grid, free)
		if !work.ForText {
			straightenJogs(l, free)
			if pass.lift {
				liftRuns(l, free)
			}
			slideFieldEnds(l, work.trackSpace())
			clearMarkedEnds(l)
		}
	}
	finishPorts(l, work)
	if !work.Pinned && slices.ContainsFunc(graph.Edges, func(e *Edge) bool { return e.HeadLabel != "" || e.TailLabel != "" }) {
		l.clearEndLabels()
	}
	l.finishWires()
	return l, nil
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
	// layout is pinned. Fixed sizes are minimum allocations here. A
	// label, loop or record can need more cells. Layout.Graph has the
	// changed settings.
	ForText bool
	// NoCompact leaves the room in the layout. Otherwise, with ortho
	// splines, which ForText uses, the layout is compacted after routing:
	// nodes, the runs of edges, labels and clusters are pushed together
	// along x and then y, while edges stretch and shrink to follow, and
	// the nodes of a rank stay in line. Edges keep their crossings and
	// nodes their order. Other splines are not compacted: sloped segments
	// would have to stay rigid and compact little. For ForText it moves
	// objects by whole character cells. NoCompact affects these layout
	// coordinates only. The text writer still tidies the rendered cells.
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
func hierarchical(graphdef *lgraph, opts Options) error {
	if opts.OrderIterations <= 0 {
		opts.OrderIterations = hier.DefaultOrderIterations
	}
	if graphdef.ForText {
		graphdef.prepareText()
	}
	graphdef.assignDefaults()
	if graphdef.Pinned {
		layoutPinned(graphdef)
		return nil
	}
	graphdef.reserveStubs(opts.NoCompact || !opts.Ranks.free(graphdef.def))
	graphdef.resolveFields()

	edges := graphdef.Edges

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
	for _, component := range components(graphdef, edges) {
		if err := hierarchicalComponent(component, opts); err != nil {
			return err
		}
		_, size := component.Bounds()
		shift := Vector{X: left}
		for _, node := range component.Nodes {
			node.Center = node.Center.Add(shift)
		}
		for _, edge := range component.Edges {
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
	return nil
}

// components splits the graph into connected components, each a Graph
// sharing the original nodes, edges and settings. Components are laid out
// independently and then placed side by side.
func components(graphdef *lgraph, edges []*ledge) []*lgraph {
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
	for _, edge := range edges {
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
	for _, edge := range edges {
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
	labelNode map[*hier.Node][]*ledge  // the labels the middle virtual node of an edge carries
	parallel  map[*ledge]int           // which of the parallel hierarchical edges an edge runs as, see build
	weights   map[[2]hier.ID][]float64 // weights of the distinct port pairs by (src, dst)
	laneCount map[*hier.Edge]int       // lanes sharing each route, see reserveLanes
	flatBelow map[*lnode]Length        // room below a node for the labels of edges along its rank
	flatLead  map[[2]hier.ID]bool      // the way edges along a rank to feedback loops lead, see placeFeedback
	bands     []feedbackBand           // the feedback loops, see placeFeedback
	hangs     [][2]*hier.Node          // parts that rank before a node, see hangBefore
	align     hier.Align

	// buffers that route fills again on every call, see route
	byRank    [][]*lnode
	edgePaths map[*hier.Edge]Path
	pathBlock Path
}

// hierarchicalComponent lays out one connected graph top to bottom,
// placing it to the right of whatever the previous components occupy.
func hierarchicalComponent(graphdef *lgraph, opts Options) error {
	c := newHierComponent(graphdef, opts)
	c.build()
	if err := c.rank(); err != nil {
		return err
	}
	c.addClusters()
	c.fieldPorts()
	c.order()
	c.reserveEnds()
	c.reserveLanes()
	c.reserveFlatLabels()
	c.sizeNodes()
	c.reserveClusterLabels()
	if err := c.position(); err != nil {
		return err
	}
	if graphdef.ForText && graphdef.Splines == SplinesOrtho && c.align == hier.Balanced {
		c.route()
		straightenNodes(c.graph, graphdef, c.route)
	}
	c.finish()
	return nil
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

// ClusterLabelSize returns the size of the graphical label at the top
// of a cluster, without the spacing between the label and the frame.
func (g *Graph) ClusterLabelSize(label string) Vector {
	if label == "" {
		return Vector{}
	}
	if draw.IsHTMLLabel(label) {
		return g.htmlLabelRadius(label, "", g.FontSize).Scale(2)
	}
	return g.textRadius(label, "", g.FontSize).Scale(2)
}

// labelSpan includes the room on both sides of the cluster label.
func (g *lgraph) labelSpan(label string) Length {
	if g.ForText {
		return Length(draw.Columns(draw.ClusterLabel(label)))*g.cellWidth() + max(2*g.EdgePadding, 3*g.cellWidth())
	}
	return g.ClusterLabelSize(label).X + 2*g.EdgePadding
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
	case c.graphdef.ForText:
		return c.graphdef.LineHeight
	}

	return c.graphdef.ClusterLabelSize(label).Y
}

// outlines returns the room the extra outlines of a node take
func outlines(node *lnode) Length { return Length(max(node.Peripheries-1, 0)) * draw.PeripheryGap }

// endSpacing is the least distance between the ends of edges along a
// node's side, see spreadEnds
const endSpacing Length = 9 * Point
