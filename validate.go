package layout

import (
	"fmt"
	"math"
)

// MaxMinLen is the largest Edge.MinLen accepted; every rank an edge
// spans costs a virtual node
const MaxMinLen = 1000

// finite reports whether none of values is NaN or infinite
func finite(values ...Length) bool {
	for _, v := range values {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return false
		}
	}
	return true
}

// Ranking converts float32 separations to signed 32-bit constraints.
func fitsGeometry(values ...Length) bool {
	for _, v := range values {
		if !(v > -math.MaxInt32 && v < math.MaxInt32) {
			return false
		}
	}
	return true
}

// validate checks that every edge connects nodes of the graph and that
// the sizes, and the positions a pinned layout keeps, are finite
func (graph *Graph) validate() error {
	if !fitsGeometry(graph.LineHeight, graph.FontSize, graph.NodePadding, graph.RowPadding, graph.EdgePadding) {
		return fmt.Errorf("graph line height, font size or padding is out of range")
	}
	known := make(map[*Node]bool, len(graph.Nodes))
	for i, node := range graph.Nodes {
		switch {
		case node == nil:
			return fmt.Errorf("node %d is nil", i)
		case node.Orientation > Mirrored|Turned270:
			return fmt.Errorf("node %d: invalid orientation", i)
		case known[node]:
			return fmt.Errorf("node %d repeats %v", i, node)
		case !fitsGeometry(node.MinSize.X, node.MinSize.Y, node.FontSize, node.LineWidth):
			return fmt.Errorf("node %v: size, font size or line width is out of range", node)
		case node.Pos != nil && !finite(node.Pos.X, node.Pos.Y):
			return fmt.Errorf("node %v: position %v is not finite", node, *node.Pos)
		}

		for _, port := range node.Ports {
			if !fitsGeometry(port.Offset, port.Stub) {
				return fmt.Errorf("node %v: port %q offset or stub is out of range", node, port.Name)
			}
		}
		known[node] = true
	}

	for i, edge := range graph.Edges {
		switch {
		case edge == nil:
			return fmt.Errorf("edge %d is nil", i)
		case edge.From == nil || edge.To == nil:
			return fmt.Errorf("edge %d has a nil endpoint", i)
		case !known[edge.From]:
			return fmt.Errorf("edge %v: node %q is not in the graph", edge, edge.From)
		case !known[edge.To]:
			return fmt.Errorf("edge %v: node %q is not in the graph", edge, edge.To)
		case !finite(Length(edge.Weight)) || !fitsGeometry(edge.FontSize, edge.LineWidth):
			return fmt.Errorf("edge %v: weight, font size or line width is out of range", edge)
		case edge.MinLen > MaxMinLen:
			return fmt.Errorf("edge %v: minimum length %d is over %d", edge, edge.MinLen, MaxMinLen)
		case edge.LabelPos != nil && !finite(edge.LabelPos.X, edge.LabelPos.Y):
			return fmt.Errorf("edge %v: label position %v is not finite", edge, *edge.LabelPos)
		}

		for _, p := range []*Vector{edge.HeadLabelPos, edge.TailLabelPos} {
			if p != nil && !finite(p.X, p.Y) {
				return fmt.Errorf("edge %v: end label position is not finite", edge)
			}
		}
		for _, p := range edge.Pos {
			if !finite(p.X, p.Y) {
				return fmt.Errorf("edge %v: path point %v is not finite", edge, p)
			}
		}
	}

	group := func(what string, nodes []*Node) error {
		if len(nodes) == 0 {
			return fmt.Errorf("%s has no nodes", what)
		}
		for _, node := range nodes {
			if node == nil || !known[node] {
				return fmt.Errorf("%s: node %v is not in the graph", what, node)
			}
		}
		return nil
	}

	for i, nodes := range graph.SameRank {
		if err := group(fmt.Sprintf("same rank group %d", i), nodes); err != nil {
			return err
		}
	}
	for _, pinned := range []struct {
		what  string
		nodes []*Node
	}{{"min rank", graph.MinRank}, {"max rank", graph.MaxRank}} {
		if len(pinned.nodes) == 0 {
			continue
		}
		if err := group(pinned.what, pinned.nodes); err != nil {
			return err
		}
	}

	clusters := make(map[*Cluster]bool, len(graph.Clusters))
	for i, cluster := range graph.Clusters {
		if cluster == nil {
			return fmt.Errorf("cluster %d is nil", i)
		}
		if clusters[cluster] {
			return fmt.Errorf("cluster %d repeats %q", i, cluster.ID)
		}
		clusters[cluster] = true
	}

	// Siblings must be disjoint, and every parent includes all nodes
	// of its children so component splitting keeps the whole tree together.
	type membership struct {
		parent *Cluster
		node   *Node
	}
	owners := make(map[membership]*Cluster)
	for _, cluster := range graph.Clusters {
		for _, node := range cluster.Nodes {
			key := membership{cluster.Parent, node}
			if other := owners[key]; other != nil && other != cluster {
				return fmt.Errorf("clusters %q and %q share node %v", other.ID, cluster.ID, node)
			}
			owners[key] = cluster
		}
	}
	for _, cluster := range graph.Clusters {
		if err := group(fmt.Sprintf("cluster %q", cluster.ID), cluster.Nodes); err != nil {
			return err
		}
		if parent := cluster.Parent; parent != nil && clusters[parent] {
			for _, node := range cluster.Nodes {
				if owners[membership{parent.Parent, node}] != parent {
					return fmt.Errorf("cluster %q: node %v missing from parent %q", cluster.ID, node, parent.ID)
				}
			}
		}
		depth := 0
		for parent := cluster.Parent; parent != nil; parent = parent.Parent {
			if !clusters[parent] {
				return fmt.Errorf("cluster %q: parent %q is not in the graph", cluster.ID, parent.ID)
			}
			if depth++; depth > len(graph.Clusters) {
				return fmt.Errorf("cluster %q: parent chain is a cycle", cluster.ID)
			}
		}
	}

	return nil
}
