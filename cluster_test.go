package layout_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/loov/layout"
	"github.com/loov/layout/format/dot"
)

// TestClusterExcludesPassingEdges checks that an edge between nodes
// outside a cluster runs beside the cluster, not through its box, when it
// passes the cluster's rank right at the cluster's position.
func TestClusterExcludesPassingEdges(t *testing.T) {
	graph := layout.NewDigraph()
	graph.Edge("checkout", "build")
	graph.Edge("checkout", "lint")
	graph.Edge("build", "unit")
	graph.Edge("build", "integration")
	passing := graph.Edge("lint", "review")
	graph.Edge("unit", "review")
	graph.Edge("integration", "review").Label = "slow"
	graph.Edge("review", "deploy").Label = "approve"
	graph.Clusters = []*layout.Cluster{{ID: "test", Nodes: []*layout.Node{graph.Node("unit"), graph.Node("integration")}}}
	l, err := layout.Hierarchical(graph, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	cluster := l.Cluster(graph.Clusters[0])
	for _, p := range l.Edge(passing).Path {
		if p.X > cluster.TopLeft.X && p.X < cluster.BottomRight.X && p.Y > cluster.TopLeft.Y && p.Y < cluster.BottomRight.Y {
			t.Errorf("lint -> review passes through the cluster at %v, cluster %v-%v", p, cluster.TopLeft, cluster.BottomRight)
		}
	}
}

// TestClusterFitsLabel checks that a cluster is at least as wide as its
// label across the top, and that its members stay inside it.
func TestClusterFitsLabel(t *testing.T) {
	for _, splines := range []layout.Splines{"", layout.SplinesOrtho} {
		graph := layout.NewDigraph()
		graph.Splines = splines
		graph.FontSize, graph.EdgePadding = 40, 1
		const measured = 300.125
		graph.MeasureText = func(line, _ string, _ Length) Length {
			if line == "a" {
				return 20
			}
			return measured
		}
		graph.Clusters = []*layout.Cluster{{ID: "c", Label: "Extremely long cluster label spanning many characters", Nodes: []*layout.Node{graph.Node("a")}}}
		l, err := layout.Hierarchical(graph, layout.Options{})
		if err != nil {
			t.Fatal(err)
		}
		cluster := l.Cluster(graph.Clusters[0])
		a := l.Node(graph.Node("a"))

		if width := cluster.Size().X; width < measured+2*graph.EdgePadding {
			t.Errorf("cluster is %v wide, too narrow for its label", width)
		}
		if a.Left() < cluster.TopLeft.X || a.Right() > cluster.BottomRight.X {
			t.Errorf("a at %v-%v outside the cluster at %v-%v", a.Left(), a.Right(), cluster.TopLeft.X, cluster.BottomRight.X)
		}
	}
}

// checkSiblingClusters checks that clusters without a common parent don't
// overlap and that no node lies inside a cluster it isn't a member of.
func checkSiblingClusters(t *testing.T, l *layout.Layout) {
	t.Helper()
	graph := l.Graph
	for i, a := range graph.Clusters {
		ab := l.Clusters[i]
		for j, b := range graph.Clusters[i+1:] {
			if a.Parent != b.Parent {
				continue
			}
			bb := l.Clusters[i+1+j]
			if ab.TopLeft.X < bb.BottomRight.X && bb.TopLeft.X < ab.BottomRight.X && ab.TopLeft.Y < bb.BottomRight.Y && bb.TopLeft.Y < ab.BottomRight.Y {
				t.Errorf("clusters %s %v-%v and %s %v-%v overlap", a.ID, ab.TopLeft, ab.BottomRight, b.ID, bb.TopLeft, bb.BottomRight)
			}
		}

		for k, node := range graph.Nodes {
			if slices.Contains(a.Nodes, node) {
				continue
			}
			if c := l.Nodes[k].Center; c.X > ab.TopLeft.X && c.X < ab.BottomRight.X && c.Y > ab.TopLeft.Y && c.Y < ab.BottomRight.Y {
				t.Errorf("%s at %v lies inside cluster %s %v-%v", node.ID, c, a.ID, ab.TopLeft, ab.BottomRight)
			}
		}
	}
}

// TestClusterSiblingsDontInterleave checks that two clusters whose nodes
// have the same mean position in a rank stay apart instead of mixing.
func TestClusterSiblingsDontInterleave(t *testing.T) {
	graph := layout.NewDigraph()
	for _, e := range [][2]string{{"n3", "n4"}, {"n1", "n5"}, {"n1", "n4"}, {"n2", "n4"}, {"n0", "n2"}, {"n5", "n4"}, {"n0", "n4"}} {
		graph.Edge(e[0], e[1])
	}
	graph.Clusters = []*layout.Cluster{
		{ID: "A", Nodes: []*layout.Node{graph.Node("n4"), graph.Node("n3")}},
		{ID: "B", Nodes: []*layout.Node{graph.Node("n1"), graph.Node("n2")}},
	}
	l, err := layout.Hierarchical(graph, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	checkSiblingClusters(t, l)
}

// TestClusterNeighborsAlign checks that two clusters side by side, each
// pushing the other while lining up its borders, settle at a sane width.
func TestClusterNeighborsAlign(t *testing.T) {
	graph := layout.NewDigraph()
	for _, e := range [][2]string{{"n6", "n0"}, {"n1", "n2"}, {"n7", "n5"}, {"n6", "n1"}, {"n6", "n5"}, {"n5", "n1"}, {"n1", "n5"}, {"n4", "n1"}, {"n7", "n3"}, {"n7", "n2"}, {"n3", "n2"}, {"n1", "n0"}, {"n7", "n0"}, {"n7", "n0"}, {"n4", "n2"}} {
		graph.AddEdge(layout.NewEdge(graph.Node(e[0]), graph.Node(e[1])))
	}
	graph.Clusters = []*layout.Cluster{
		{ID: "A", Nodes: []*layout.Node{graph.Node("n0"), graph.Node("n2"), graph.Node("n4")}},
		{ID: "B", Nodes: []*layout.Node{graph.Node("n7"), graph.Node("n5")}},
	}
	l, err := layout.Hierarchical(graph, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	checkSiblingClusters(t, l)

	// every node side by side, with room to spare
	var total Length
	for _, box := range l.Nodes {
		total += box.Size.X
	}
	for i, cluster := range graph.Clusters {
		box := l.Clusters[i]
		if width := box.BottomRight.X - box.TopLeft.X; width > total {
			t.Errorf("cluster %s is %v wide, want at most %v", cluster.ID, width, total)
		}
	}
}

// TestClusterBoxesRelayout checks that force and pinned layouts box
// clusters around their nodes, also after the graph changes or a pinned
// node moves.
func TestClusterBoxesRelayout(t *testing.T) {
	build := func() (*layout.Graph, *layout.Cluster) {
		graph := layout.NewDigraph()
		graph.Edge("a", "b")
		graph.Edge("b", "c")
		graph.Edge("c", "d")
		cluster := &layout.Cluster{ID: "c", Label: "c", Nodes: []*layout.Node{graph.Node("b"), graph.Node("c")}}
		graph.Clusters = []*layout.Cluster{cluster}
		return graph, cluster
	}

	encloses := func(l *layout.Layout, cluster *layout.Cluster) bool {
		box := l.Cluster(cluster)
		for _, node := range cluster.Nodes {
			n := l.Node(node)
			if n.Left() < box.TopLeft.X || n.Right() > box.BottomRight.X ||
				n.Top() < box.TopLeft.Y || n.Bottom() > box.BottomRight.Y {
				return false
			}
		}

		return true
	}

	graph, cluster := build()
	l, err := layout.Force(graph, layout.ForceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !encloses(l, cluster) {
		t.Errorf("force: box %v misses its nodes", l.Cluster(cluster))
	}
	graph.Edge("b", "e")
	graph.Edge("e", "f")
	l, err = layout.Force(graph, layout.ForceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !encloses(l, cluster) {
		t.Errorf("force with more edges: box %v misses its nodes", l.Cluster(cluster))
	}

	graph, cluster = build()
	l, err = layout.Hierarchical(graph, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for i, node := range graph.Nodes {
		pos := l.Nodes[i].Center
		node.Pos = &pos
	}
	graph.Node("b").Pos.X += 200
	l, err = layout.Force(graph, layout.ForceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !encloses(l, cluster) {
		t.Errorf("pinned after moving a node: box %v misses its nodes", l.Cluster(cluster))
	}
}

type Length = layout.Length

// TestClusterOneRankCrossings checks that a node outside a cluster of one
// rank moves to the side its edge ends on: the borders of such a cluster
// have no edges, and transpose used to swap members past them, which put
// the cluster back on the wrong side.
func TestClusterOneRankCrossings(t *testing.T) {
	graphs, err := dot.Parse(strings.NewReader(`digraph {
		node [shape=record];
		sw [label="{sw|{<p0> a|<p1> b|<p2> c}}"];
		out [label="{out|{<p0> in}}"];
		x [label="{x|{<p0> o}}"];
		y [label="{y|{<p0> o}}"];
		sw:p0 -> out:p0;
		x:p0 -> sw:p1;
		y:p0 -> sw:p2;
		subgraph cluster_c { x; }
	}`))
	if err != nil {
		t.Fatal(err)
	}
	l, err := layout.Hierarchical(graphs[0], layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if d := layout.Diagnose(l); d.EdgeCrossings != 0 {
		t.Errorf("crossings = %d, want 0: %v", d.EdgeCrossings, d.Details)
	}
}

// TestEdgesStayOutOfOtherClusters checks that no bend of an edge lies
// inside the box of a cluster that neither of its nodes is in: a detour
// around a node inside such a cluster would hook into the box and out
// again.
func TestEdgesStayOutOfOtherClusters(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "graphviz", "*.gv"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		t.Run(strings.TrimSuffix(filepath.Base(file), ".gv"), func(t *testing.T) {
			graphs, err := dot.ParseFile(file)
			if err != nil {
				t.Fatal(err)
			}
			l, err := layout.Hierarchical(graphs[0], layout.Options{})
			if err != nil {
				t.Fatal(err)
			}
			for c, cluster := range l.Graph.Clusters {
				box := l.Clusters[c]
				for e, edge := range l.Graph.Edges {
					if slices.Contains(cluster.Nodes, edge.From) || slices.Contains(cluster.Nodes, edge.To) {
						continue
					}
					path := l.Edges[e].Path
					for _, p := range path[1 : len(path)-1] {
						if p.X > box.TopLeft.X && p.X < box.BottomRight.X && p.Y > box.TopLeft.Y && p.Y < box.BottomRight.Y {
							t.Errorf("edge %s -> %s bends at %v inside cluster %q", edge.From.ID, edge.To.ID, p, cluster.Label)
						}
					}
				}
			}
		})
	}
}

func TestClusterLabelStrip(t *testing.T) {
	for _, dir := range []layout.RankDir{layout.TopToBottom, layout.BottomToTop, layout.LeftToRight, layout.RightToLeft} {
		for _, no := range []bool{false, true} {
			g := layout.NewGraph()
			g.RankDir, g.Splines, g.NodePadding = dir, layout.SplinesOrtho, 4
			g.Clusters = []*layout.Cluster{{Nodes: []*layout.Node{g.Node("a")}, Label: "one\ntwo\nthree"}}
			l, err := layout.Hierarchical(g, layout.Options{NoCompact: no})
			if err != nil {
				t.Fatal(err)
			}
			if gap := l.Nodes[0].Top() - l.Clusters[0].TopLeft.Y; gap < 3*g.LineHeight-0.001 {
				t.Errorf("%s NoCompact=%v label strip %v", dir, no, gap)
			}
		}
	}
}
func TestClusterMarkupWidth(t *testing.T) {
	g := layout.NewGraph()
	g.Splines = layout.SplinesOrtho
	g.Clusters = []*layout.Cluster{{Nodes: []*layout.Node{g.Node("a")}, Label: "<<b><i><u>hi</u></i></b>>"}}
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if width := l.Clusters[0].Size().X; width > 100 {
		t.Errorf("markup counted as text: %v", width)
	}
}
func TestTextClusterMinWidth(t *testing.T) {
	for _, label := range []string{"abcdefghijklmnoABCDEFGHIJKLMNO", "abcdefghijklmno\nABCDEFGHIJKLMNO"} {
		g := layout.NewDigraph()
		g.Clusters = []*layout.Cluster{{Nodes: []*layout.Node{g.Node("a")}, Label: label}, {Nodes: []*layout.Node{g.Node("b")}, Label: "second"}}
		g.Edge("a", "c")
		g.Edge("b", "c")
		l, err := layout.Hierarchical(g, layout.Options{ForText: true})
		if err != nil {
			t.Fatal(err)
		}
		checkSiblingClusters(t, l)
		if got, want := l.Clusters[0].Size().X, Length(len(label)+3)*l.Graph.FontSize*0.55; got < want-0.001 {
			t.Errorf("%q frame %v, want at least %v", label, got, want)
		}
	}
}

func TestNestedClusterLabelStrip(t *testing.T) {
	g := layout.NewGraph()
	g.NodePadding, g.Splines = 4, layout.SplinesOrtho
	o := &layout.Cluster{Label: "abc\ndef\nlong", Nodes: []*layout.Node{g.Node("a")}}
	c := &layout.Cluster{Label: "inner", Nodes: o.Nodes, Parent: o}
	g.Clusters = []*layout.Cluster{c, o}
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if gap := l.Cluster(c).TopLeft.Y - l.Cluster(o).TopLeft.Y; gap < 3*g.LineHeight {
		t.Errorf("inner frame intrudes on label: %v", gap)
	}
}
