package util

import (
	"slices"
	"testing"
)

func TestSplitProportionally(t *testing.T) {
	tests := []struct {
		name    string
		total   int64
		weights []int64
		want    []int64
	}{
		{"one payer gets everything", 1500, []int64{4500}, []int64{1500}},
		{"exact split", 1000, []int64{1000, 3000}, []int64{250, 750}},
		{"leftover grosz goes to the first payer", 1500, []int64{2000, 2500}, []int64{667, 833}},
		{"leftover grosz goes to the first payer whatever they paid", 1500, []int64{2500, 2000}, []int64{834, 666}},
		{"leftover grosze go one each in order", 2, []int64{1, 1, 1}, []int64{1, 1, 0}},
		{"leftover grosz skips who paid nothing", 1, []int64{0, 1, 1}, []int64{0, 1, 0}},
		{"whole amount back", 4500, []int64{2000, 2500}, []int64{2000, 2500}},
		{"nothing to split", 0, []int64{2000, 2500}, []int64{0, 0}},
		{"nobody paid", 1500, []int64{}, []int64{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SplitProportionally(tt.total, tt.weights); !slices.Equal(got, tt.want) {
				t.Fatalf("SplitProportionally(%d, %v) = %v, want %v", tt.total, tt.weights, got, tt.want)
			}
		})
	}
}
