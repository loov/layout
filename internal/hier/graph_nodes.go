package hier

import (
	"cmp"
	"slices"
)

// NodeSet is a dense node set
type NodeSet []bool

// NewNodeSet returns new set for n nodes
func NewNodeSet(n int) NodeSet { return make(NodeSet, n) }

// Add includes node in set
func (nodes NodeSet) Add(n *Node) { nodes[n.ID] = true }

// Remove removes node from set
func (nodes NodeSet) Remove(n *Node) { nodes[n.ID] = false }

// Contains whether node is in set
func (nodes NodeSet) Contains(n *Node) bool { return nodes[n.ID] }

// Include includes node in set, returns false when node already exists
func (nodes NodeSet) Include(n *Node) bool {
	if nodes.Contains(n) {
		return false
	}
	nodes.Add(n)
	return true
}

// Nodes is a list of nodes
type Nodes []*Node

// Clear clears the list
func (nodes *Nodes) Clear() { *nodes = nil }

// Append adds node to the list without checking for duplicates
func (nodes *Nodes) Append(node *Node) { *nodes = append(*nodes, node) }

// Remove removes node, including any duplicates
func (nodes *Nodes) Remove(node *Node) {
	*nodes = slices.DeleteFunc(*nodes, func(n *Node) bool { return n == node })
}

// Normalize sorts by ID and removes duplicates from the list
func (nodes *Nodes) Normalize() {
	slices.SortStableFunc(*nodes, func(a, b *Node) int { return cmp.Compare(a.ID, b.ID) })
	*nodes = slices.Compact(*nodes)
}

// SortDescending sorts nodes in descending order of outdegree
func (nodes Nodes) SortDescending() Nodes {
	slices.SortStableFunc(nodes, func(a, b *Node) int {
		if a.OutDegree() == b.OutDegree() {
			return cmp.Compare(a.InDegree(), b.InDegree())
		}
		return cmp.Compare(b.OutDegree(), a.OutDegree())
	})

	return nodes
}
