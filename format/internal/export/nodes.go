// Package export prepares graph data shared by the file writers.
package export

import (
	"strconv"
	"strings"

	"github.com/loov/layout"
	"github.com/loov/layout/internal/draw"
)

// Label removes private alignment, style and literal-HTML marks.
func Label(s string) string {
	s = strings.TrimPrefix(draw.StripStyle(s), "\u200b")
	return strings.ReplaceAll(strings.ReplaceAll(s, draw.LeftMark, ""), draw.RightMark, "")
}

// NodeIDs preserves the first definition of each name, assigning stable
// names to anonymous nodes and later definitions with the same name.
func NodeIDs(nodes []*layout.Node) func(*layout.Node) string {
	return ids(nodes, "_node", func(n *layout.Node) string { return n.ID })
}

// ClusterIDs reserves names after applying the prefix DOT requires.
func ClusterIDs(clusters []*layout.Cluster, dot bool) func(*layout.Cluster) string {
	prefix := "_cluster"
	if dot {
		prefix = "cluster_"
	}
	return ids(clusters, prefix, func(c *layout.Cluster) string {
		if dot && c.ID != "" && !strings.HasPrefix(c.ID, "cluster") {
			return prefix + c.ID
		}
		return c.ID
	})
}

func ids[T comparable](items []T, prefix string, name func(T) string) func(T) string {
	used := map[string]bool{}
	for _, v := range items {
		used[name(v)] = false
	}
	assigned := make(map[T]string, len(items))
	next := 0
	for _, v := range items {
		if assigned[v] != "" {
			continue
		}
		id := name(v)
		if id == "" || used[id] {
			for {
				id = prefix + strconv.Itoa(next)
				next++
				if _, taken := used[id]; !taken {
					break
				}
			}
		}
		assigned[v] = id
		used[id] = true
	}
	return func(v T) string { return assigned[v] }
}
