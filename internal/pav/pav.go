// Package pav spreads ordered positions apart by pooling adjacent
// violators, the isotonic regression algorithm.
package pav

// Separate moves the ordered positions want as little as possible, by
// squared distance times weight, so that neighbors are at least gap apart
// and all lie within [lo, hi]; a heavier position moves less. Shifting
// position i by i*gap turns the gaps into an order constraint, solved by
// pooling adjacent violators. The positions go in xs, which is reused.
func Separate[F ~float64](xs, want []F, weight []float64, gap, lo, hi F) []F {
	type block struct {
		sum, weight float64
		n           int
	}

	// most callers have few positions
	var buf [16]block
	blocks := buf[:0]
	for i, x := range want {
		blocks = append(blocks, block{(float64(x) - float64(i)*float64(gap)) * weight[i], weight[i], 1})
		for len(blocks) > 1 {
			a, b := blocks[len(blocks)-2], blocks[len(blocks)-1]
			if a.sum/a.weight <= b.sum/b.weight {
				break
			}
			blocks = append(blocks[:len(blocks)-2], block{a.sum + b.sum, a.weight + b.weight, a.n + b.n})
		}
	}

	xs = xs[:0]
	for _, b := range blocks {
		y := min(max(b.sum/b.weight, float64(lo)), float64(hi-F(len(want)-1)*gap))
		for range b.n {
			xs = append(xs, F(y+float64(len(xs))*float64(gap)))
		}
	}

	return xs
}
