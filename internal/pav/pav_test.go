package pav

import (
	"slices"
	"testing"
)

func TestSeparate(t *testing.T) {
	for _, tc := range []struct {
		want   []float64
		weight []float64
		out    []float64
	}{
		{[]float64{0, 10, 20}, []float64{1, 1, 1}, []float64{0, 10, 20}},
		{[]float64{0, 0}, []float64{1, 1}, []float64{-5, 5}},
		{[]float64{0, 0}, []float64{1, 3}, []float64{-7.5, 2.5}},
		{[]float64{-5, 0, 5}, []float64{1, 1, 1}, []float64{-10, 0, 10}},
		{[]float64{90, 100}, []float64{1, 1}, []float64{85, 95}}, // clamped to hi
	} {
		got := Separate(nil, tc.want, tc.weight, 10, -100, 95)
		if !slices.Equal(got, tc.out) {
			t.Errorf("Separate(%v, %v) = %v, want %v", tc.want, tc.weight, got, tc.out)
		}
	}
}
