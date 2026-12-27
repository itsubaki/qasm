package eval_test

import (
	"testing"

	"github.com/itsubaki/qasm/internal/eval"
)

func TestBinary_unsignedShiftPreservesWidth(t *testing.T) {
	for width := 1; width <= 64; width++ {
		maximum := (uint(1) << width) - 1
		high := uint(1) << (width - 1)

		x, err := eval.CastInteger(high, width, true)
		if err != nil {
			t.Errorf("CastInteger(%d, %d, true): %v", high, width, err)
			continue
		}

		shifted, err := eval.Binary(x, uint(1), "<<")
		if err != nil || eval.Unwrap(shifted) != uint(0) {
			t.Errorf("width %d: Binary(%d, 1, <<) = %v, want 0, err = %v", width, high, shifted, err)
			continue
		}

		inverted, err := eval.Unary(shifted, "~")
		if err != nil || eval.Unwrap(inverted) != maximum {
			t.Errorf("width %d: Unary(0, ~) = %v, want %d, err = %v", width, inverted, maximum, err)
		}
	}
}
