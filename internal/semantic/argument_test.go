package semantic_test

import (
	"testing"

	"github.com/itsubaki/qasm/internal/semantic"
)

func TestBroadcast(t *testing.T) {
	cases := []struct {
		name     string
		sizes    []int
		wantOK   bool
		wantSize int
	}{
		{
			name:     "onlyScalars",
			wantOK:   true,
			wantSize: 1,
		},
		{
			name:     "matchingRegisters",
			sizes:    []int{3, 3},
			wantOK:   true,
			wantSize: 3,
		},
		{
			name:     "singleWireRegister",
			sizes:    []int{1, 3},
			wantOK:   false,
			wantSize: 1,
		},
		{
			name:     "emptyRegister",
			sizes:    []int{0, 2},
			wantOK:   false,
			wantSize: 0,
		},
	}

	for _, c := range cases {
		var b semantic.Broadcast
		ok := true
		for _, size := range c.sizes {
			if !b.Add(size) {
				ok = false
				break
			}
		}

		if ok != c.wantOK || b.Size() != c.wantSize {
			t.Errorf("%s: broadcast %v: ok=%v size=%d, want ok=%v size=%d", c.name, c.sizes, ok, b.Size(), c.wantOK, c.wantSize)
		}
	}
}

func TestQubitSet_Add(t *testing.T) {
	cases := []struct {
		name string
		ids  []int
		want int
		ok   bool
	}{
		{
			name: "distinct",
			ids:  []int{2, 3},
			ok:   true,
		},
		{
			name: "firstRepeatedOperand",
			ids:  []int{2, 2, 0},
			want: 2,
			ok:   false,
		},
		{
			name: "previousOperand",
			ids:  []int{3, 0, 1},
			want: 0,
			ok:   false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			seen := semantic.QubitSet[int]{0: true, 1: true}

			got, ok := seen.Add(c.ids)
			if ok != c.ok || (!ok && got != c.want) {
				t.Errorf("Add(%v) = (%d, %t), want (%d, %t)", c.ids, got, ok, c.want, c.ok)
			}
		})
	}
}
