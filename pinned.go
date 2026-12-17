package layout

import (
	"slices"
)

// layoutPinned keeps node positions, joins missing paths and places
// labels without a position near the middle of their path.
func layoutPinned(graph *lgraph) {
	graph.resolveFields()
	boxClusters(graph)
	loops := countLoops(graph.Edges)
	given := map[*ledge]bool{} // label positions that stay
	for _, edge := range graph.Edges {
		given[edge] = graph.Pinned && edge.def.LabelPos != nil
	}
	defer nudgeLabels(graph.Edges, graph.Nodes, graph.Clusters, graph.EdgePadding, graph.CornerRadius(), given)
	pairs := newPairs(graph)
	for _, edge := range graph.Edges {
		if len(edge.Path) < 2 {
			if edge.loop() {
				// width and height are margins, how far the loop reaches
				// out from the node: the same on every side, its half width
				edge.Path = graph.loopPath(edge, edge.From.Radius.X, edge.From.Radius.X, loops.next(edge), loops.count[edge.From], false)
			} else {
				// edges between the same nodes run side by side,
				// shifted across the line between the nodes
				shift := pairs.shift(edge, 2*graph.EdgePadding)
				from := edge.From.outlineAlong(edge.From.Center.Add(shift), edge.To.Center.Add(shift))
				to := edge.To.outlineAlong(edge.To.Center.Add(shift), edge.From.Center.Add(shift))
				from = graph.portPoint(edge.From, edge.FromField, edge.FromPort, from)
				to = graph.portPoint(edge.To, edge.ToField, edge.ToPort, to)
				edge.Path = Path{from}
				if graph.Splines != SplinesLine {
					if !edge.freeStart() {
						edge.Path = append(edge.Path, graph.pinnedBends(edge.From, edge.FromPort, from, to)...)
					}
					if !edge.freeEnd() {
						end := graph.pinnedBends(edge.To, edge.ToPort, to, from)
						slices.Reverse(end)
						edge.Path = append(edge.Path, end...)
					}
				}
				edge.Path = append(edge.Path, to)
			}
		}
		if edge.Label != "" && !given[edge] {
			edge.LabelPos = edge.Path.middle().Add(Vector{edge.LabelRadius.X + graph.EdgePadding, 0})
		}
	}
}

// pinnedBends takes a port facing away from the destination around
// the nearer corner and past its own node.
func (graph *lgraph) pinnedBends(node *lnode, side Compass, p, q Vector) Path {
	if side == Center || !node.rect().grow(-epsilon).hitBy(p, q) {
		return nil
	}
	if side == CompassAuto {
		side = boxSide(node, p)
	}
	d := compassDirs[fieldSide(side)]
	out := Vector{Length(d[0]), Length(d[1])}
	along := Vector{-out.Y, out.X}
	if midpoint(p, q).Sub(node.Center).Dot(along) < 0 {
		along = along.Scale(-1)
	}
	depth := reach(out, node.Radius) + graph.EdgePadding
	width := reach(along, node.Radius) + graph.EdgePadding
	corner := node.Center.Add(along.Scale(width))
	first := node.Center.Add(out.Scale(depth))
	bends := Path{first.Add(along.Scale(p.Sub(node.Center).Dot(along))), corner.Add(out.Scale(depth))}
	if q.Sub(node.Center).Dot(along) < width {
		bends = append(bends, corner.Sub(out.Scale(depth)))
	}
	return bends
}

// boxClusters boxes clusters around their nodes and nested clusters,
// padded, with a strip for the label on top and room for its width, for
// layouts that place nodes without making room for clusters.
func boxClusters(graph *lgraph) {
	pad := max(graph.EdgePadding, graph.RowPadding/2)
	byDepth := slices.Clone(graph.Clusters)
	slices.SortStableFunc(byDepth, func(a, b *lcluster) int { return b.depth() - a.depth() })
	for _, cluster := range byDepth {
		b := emptyRect()
		for _, node := range cluster.Nodes {
			b.add(node.rect())
		}
		for _, inner := range graph.Clusters {
			if inner.Parent == cluster {
				b.add(inner.rect())
			}
		}
		if b.empty() {
			continue // nothing inside
		}
		b = b.grow(pad)
		tl, br := b.Min, b.Max
		if cluster.Label != "" {
			height := graph.LineHeight
			if !graph.ForText {
				height = graph.ClusterLabelSize(cluster.Label).Y
			}
			tl.Y -= height
			if grow := graph.labelSpan(cluster.Label) - (br.X - tl.X); grow > 0 {
				tl.X, br.X = tl.X-grow/2, br.X+grow/2
			}
		}
		cluster.TopLeft, cluster.BottomRight = tl, br
	}
}
