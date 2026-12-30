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
