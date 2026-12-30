package value_test

import (
	"math"
	"reflect"
	"testing"

	"github.com/itsubaki/qasm/angle"
	"github.com/itsubaki/qasm/internal/value"
)

func TestUnary(t *testing.T) {
	cases := []struct {
		op      string
		operand any
		want    any
	}{
		{
			op:      "~",
			operand: value.Bit(false),
			want:    value.Bit(true),
		},
		{
			op:      "~",
			operand: angle.New(4, math.Pi/2),
			want: &angle.Angle{
				Bits:      4,
				K:         11,
				BitString: "1011",
			},
		},
		{
			op:      "-",
			operand: angle.New(4, math.Pi/2),
			want: &angle.Angle{
				Bits:      4,
				K:         12,
				BitString: "1100",
			},
		},
		{
			op:      "+",
			operand: uint(2),
			want:    uint(2),
		},
		{
			op:      "-",
			operand: int64(3),
			want:    int64(-3),
		},
		{
			op:      "!",
			operand: true,
			want:    false,
		},
		{
			op:      "~",
			operand: []bool{true, false},
			want:    []bool{false, true},
		},
	}

	for _, c := range cases {
		got, err := value.Unary(c.op, c.operand)
		if err != nil {
			t.Errorf("Unary(%q, %v): %v", c.op, c.operand, err)
			continue
		}

		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("Unary(%q, %v) = %v (%T), want %v (%T)", c.op, c.operand, got, got, c.want, c.want)
		}
	}
}
