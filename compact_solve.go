package layout

import (
	"math"

	"github.com/loov/layout/internal/hier"
)

// constraint is d[b] - d[a] >= min; elastic marks the run of an edge
// between a and b, whose length shortenRuns shortens
type constraint struct {
	a, b    int
	min     int
	elastic bool
}

// leastSolution returns the least d with d[v] >= lower[v] that satisfies
// cons, by longest paths: every variable starts at its bound and is
// raised along the constraints until none is violated. The least
// solution exists and the queue drains as long as some solution does,
// which d = 0 is when every bound and minimum is at most 0, as the
// constraints compactAxis makes are.
func leastSolution(n int, cons []constraint, lower []int) []int {
	out := make([][]int, n)
	for i, c := range cons {
		out[c.a] = append(out[c.a], i)
	}
	d := append([]int(nil), lower...)
	queued := make([]bool, n)
	queue := make([]int, 0, n)
	for v := range n {
		queue = append(queue, v)
		queued[v] = true
	}
	for len(queue) > 0 {
		v := queue[0]
		queue = queue[1:]
		queued[v] = false
		for _, i := range out[v] {
			c := cons[i]
			if d[c.b] < d[v]+c.min {
				d[c.b] = d[v] + c.min
				if !queued[c.b] {
					queued[c.b] = true
					queue = append(queue, c.b)
				}
			}
		}
	}

	return d
}

// shortenRuns shortens the elastic runs of edges as much as it can
// without widening the drawing past the least solution d, by network
// simplex: two more variables bound the drawing, where every variable
// reaches from lower[v] to reach[v] past where it moves to.
func shortenRuns(n int, cons []constraint, lower, reach, d []int) []int {
	left, right := int32(n), int32(n+1)
	x := make([]int32, n+2)
	width := math.MinInt32
	for v := range n {
		x[v] = int32(d[v])
		width = max(width, d[v]+reach[v])
	}
	x[right] = int32(width)
	var tail, head, minlen []int32
	var weight []float32
	add := func(a, b int32, min int, w float32) {
		tail = append(tail, a)
		head = append(head, b)
		minlen = append(minlen, int32(min))
		weight = append(weight, w)
	}
	for _, c := range cons {
		w := float32(0)
		if c.elastic {
			w = 1
		}
		add(int32(c.a), int32(c.b), c.min, w)
	}

	for v := range n {
		add(left, int32(v), lower[v], 0)
		add(int32(v), right, reach[v], 0)
	}
	add(right, left, -width, 0)
	hier.NetworkSimplex(x, tail, head, weight, minlen)
	out := make([]int, n)
	for v := range out {
		out[v] = int(x[v] - x[left])
	}
	return out
}
