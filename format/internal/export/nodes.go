// Package export prepares graph data shared by the file writers.
package export

import (
	"slices"
	"strconv"
	"strings"

	"github.com/loov/layout"
	"github.com/loov/layout/internal/draw"
)

// Label removes alignment marks from labels for formats without line alignment.
func Label(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, draw.LeftMark, ""), draw.RightMark, "")
}

// NodeIDs assigns anonymous nodes stable IDs that don't collide with named nodes.
func NodeIDs(nodes []*layout.Node) func(*layout.Node) string {
	var ids map[*layout.Node]string
	if slices.ContainsFunc(nodes, func(n *layout.Node) bool { return n.ID == "" }) {
		ids = make(map[*layout.Node]string)
		used := make(map[string]bool, len(nodes))
		for _, n := range nodes {
			used[n.ID] = true
		}
		next := 0
		for _, n := range nodes {
			if n.ID != "" || ids[n] != "" {
				continue
			}
			for {
				name := "_node" + strconv.Itoa(next)
				next++
				if !used[name] {
					ids[n] = name
					break
				}
			}
		}
	}
	return func(n *layout.Node) string {
		if n.ID != "" {
			return n.ID
		}
		return ids[n]
	}
}
