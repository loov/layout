package hier

import (
	"slices"
	"testing"
	"testing/quick"
)

func TestDecycle(t *testing.T) {
	for _, testgraph := range TestGraphs {
		t.Run(testgraph.Name, func(t *testing.T) {
			graph := testgraph.Make()
			beforeCount := graph.CountUndirectedLinks()

			Decycle(graph)

			if err := graph.CheckErrors(); err != nil {
				t.Errorf("got errors: %v\n%v", err, graph.EdgeMatrixString())
			}
			if graph.IsCyclic() {
				t.Errorf("got cycles\n%v", graph.EdgeMatrixString())
			}
			if afterCount := graph.CountUndirectedLinks(); beforeCount != afterCount {
				t.Errorf("too many edges removed %v -> %v", beforeCount, afterCount)
			}
		})
	}
}

func TestDecycleRandom(t *testing.T) {
	err := quick.Check(func(graph *Graph) bool {
		Decycle(graph)
		if err := graph.CheckErrors(); err != nil {
			t.Errorf("invalid %v:\n%v", err, graph.EdgeMatrixString())
			return false
		}
		if graph.IsCyclic() {
			t.Errorf("cyclic:\n%v", graph.EdgeMatrixString())
			return false
		}
		return true
	}, nil)
	if err != nil {
		t.Error(err)
	}
}

func TestDecycleMinimal(t *testing.T) {
	// A->B, A->C, B->D, C->D, D->A: only D->A needs reversing
	graph := NewGraphFromEdgeList([][]int{0: {1, 2}, 1: {3}, 2: {3}, 3: {0}})
	Decycle(graph)
	if got := graph.ConvertToEdgeList(); len(got[3]) != 0 || len(got[0]) != 3 {
		t.Errorf("expected only D->A reversed, got %v", got)
	}
}

func TestDecycleFewestReversed(t *testing.T) {
	// 0->4, 4->2, 4->3, 3->2, 1->3, 2->0: searching from 4, which has the
	// most edges out, reverses 4->2 and 4->3; reversing 2->0 or 0->4 is enough
	edges := [][]int{0: {4}, 1: {3}, 2: {0}, 3: {2}, 4: {2, 3}}
	graph := NewGraphFromEdgeList(edges)
	Decycle(graph)
	got := graph.ConvertToEdgeList()
	kept := 0
	for src, dsts := range edges {
		for _, dst := range dsts {
			if slices.Contains(got[src], dst) {
				kept++
			}
		}
	}
	if kept != 5 {
		t.Errorf("expected one edge reversed, got %v", got)
	}
}

func BenchmarkDecycle(b *testing.B) {
	for _, size := range BenchmarkGraphSizes {
		b.Run(size.Name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				graph := GenerateRegularGraph(size.Nodes, size.Connections)
				Decycle(graph)
			}
		})
	}
}

func TestDecyclePreservesAntiparallelMinimumLengths(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		forward, backward, want int32
	}{
		{"longer reverse", 2, 5, 5},
		{"longer forward", 5, 2, 5},
		{"default forward", 1, 0, 1},
		{"default reverse", 0, 1, 1},
		{"zero", 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			graph := NewGraph()
			a, b := graph.AddNode(), graph.AddNode()
			graph.AddEdge(a, b)
			graph.AddEdge(b, a)
			graph.SetMinLen(a, b, tc.forward)
			graph.SetMinLen(b, a, tc.backward)
			Decycle(graph)
			for _, src := range graph.Nodes {
				for _, dst := range src.Out {
					if got := graph.MinLen(src, dst); got != tc.want {
						t.Fatalf("minimum length = %d, want %d", got, tc.want)
					}
				}
			}
			Rank(graph)
			if span := max(a.Rank, b.Rank) - min(a.Rank, b.Rank); span < int(tc.want) {
				t.Fatalf("rank span = %d, want >= %d", span, tc.want)
			}
		})
	}
}

func TestBackwardMergesWeightOnce(t *testing.T) {
	g := NewGraph()
	a, b := g.AddNode(), g.AddNode()
	g.AddWeightedEdge(a, b, 3)
	g.AddWeightedEdge(b, a, 7)
	g.Backward = map[[2]ID]bool{{b.ID, a.ID}: true}
	Decycle(g)
	if len(a.Out) != 1 || g.OutWeight(a) != 10 {
		t.Fatalf("got %d edges weighing %v", len(a.Out), g.OutWeight(a))
	}
}

func TestDecycleCopies(t *testing.T) {
	for _, copies := range [][2]int{{2, 1}, {1, 2}} {
		g := NewGraph()
		a, b := g.AddNode(), g.AddNode()
		for range copies[0] {
			g.AddWeightedEdge(a, b, 3)
		}
		for range copies[1] {
			g.AddWeightedEdge(b, a, 7)
		}
		g.Backward = map[[2]ID]bool{{b.ID, a.ID}: true}
		g.Unseen = map[[2]ID]bool{{b.ID, a.ID}: true}
		want := g.OutWeight(a) + g.OutWeight(b)
		Decycle(g)
		if len(a.Out) != 1 || g.OutWeight(a) != want || len(g.Unseen) > 0 {
			t.Errorf("%v copies, got %v edges of weight %v, unseen %v", copies, len(a.Out), g.OutWeight(a), g.Unseen)
		}
	}
}

func TestDecycleBothBackward(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		g := NewGraph()
		a, b := g.AddNode(), g.AddNode()
		if reverse {
			a, b = b, a
		}
		g.AddWeightedEdge(a, b, 3)
		g.AddWeightedEdge(b, a, 7)
		g.Backward = map[[2]ID]bool{{b.ID, a.ID}: true, {a.ID, b.ID}: true}
		g.Unseen = map[[2]ID]bool{{b.ID, a.ID}: true, {a.ID, b.ID}: true}
		Decycle(g)
		if g.OutWeight(a) != 10 || len(g.Unseen) != 1 || !g.Unseen[[2]ID{a.ID, b.ID}] {
			t.Errorf("weight %v, unseen %v", g.OutWeight(a), g.Unseen)
		}
	}
}
