package value_test

import (
	"fmt"
	"math"
	"reflect"
	"testing"

	"github.com/itsubaki/qasm/angle"
	"github.com/itsubaki/qasm/internal/value"
)

func ExampleCast() {
	bits, err := value.Cast(3, "bit", 4)
	if err != nil {
		panic(err)
	}

	fmt.Println(bits)

	// Output:
	// [false false true true]
}

func TestCast(t *testing.T) {
	cases := []struct {
		name  string
		input any
		kind  string
		width int
		want  any
	}{
		{
			name:  "scalarBitToAngle",
			input: value.Bit(true),
			kind:  "angle",
			width: 1,
			want: &angle.Angle{
				Bits:      1,
				K:         1,
				BitString: "1",
			},
		},
		{
			name:  "boolToSingleBitRegister",
			input: false,
			kind:  "bit",
			width: 1,
			want:  []bool{false},
		},
		{
			name:  "scalarBit",
			input: nil,
			kind:  "bit",
			width: value.Unsized,
			want:  false,
		},
		{
			name:  "singleBitVector",
			input: nil,
			kind:  "bit",
			width: 1,
			want:  []bool{false},
		},
		{
			name:  "unsignedWrap",
			input: int64(-1),
			kind:  "uint",
			width: 3,
			want:  uint(7),
		},
		{
			name:  "signedBits",
			input: []bool{true, true, false},
			kind:  "int",
			width: 3,
			want:  int64(-2),
		},
		{
			name:  "angleFromBits",
			input: []bool{true, false, false, false},
			kind:  "angle",
			width: 4,
			want: &angle.Angle{
				Bits:      4,
				K:         8,
				BitString: "1000",
			},
		},
	}

	for _, c := range cases {
		got, err := value.Cast(c.input, c.kind, c.width)
		if err != nil {
			t.Errorf("%s: Cast(%v, %q, %d): %v", c.name, c.input, c.kind, c.width, err)
			continue
		}

		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Cast(%v, %q, %d) = %v (%T), want %v (%T)", c.name, c.input, c.kind, c.width, got, got, c.want, c.want)
		}
	}
}

func TestOperandType(t *testing.T) {
	type want struct {
		Kind  string
		Width int
	}

	cases := []struct {
		kind  string
		width int
		want  want
	}{
		{
			kind:  "int",
			width: 3,
			want: want{
				Kind:  "int",
				Width: 3,
			},
		},
		{
			kind:  "uint",
			width: value.Unsized,
			want: want{
				Kind:  "uint",
				Width: value.Unsized,
			},
		},
		{
			kind:  "float",
			width: 32,
			want: want{
				Kind:  "float",
				Width: value.Unsized,
			},
		},
		{
			kind:  "angle",
			width: 4,
			want: want{
				Kind:  "angle",
				Width: 4,
			},
		},
		{
			kind:  "angle",
			width: value.Unsized,
			want: want{
				Kind:  "angle",
				Width: 64,
			},
		},
		{
			kind:  "bit",
			width: value.Unsized,
			want: want{
				Kind:  "bool",
				Width: value.Unsized,
			},
		},
		{
			kind:  "bit",
			width: 1,
			want: want{
				Kind:  "bit",
				Width: 1,
			},
		},
	}

	for _, c := range cases {
		operand, err := value.CastOperand(nil, c.kind, c.width)
		if err != nil {
			t.Errorf("CastOperand(nil, %q, %d): %v", c.kind, c.width, err)
			continue
		}

		kind, width := value.OperandType(operand)
		if kind != c.want.Kind || width != c.want.Width {
			t.Errorf("OperandType(%s[%d]) = (%q, %d), want (%q, %d)", c.kind, c.width, kind, width, c.want.Kind, c.want.Width)
		}
	}
}

// A bit vector and the same unsigned integer must round identically.
func TestNumberBitRounding(t *testing.T) {
	for _, n := range []uint{1<<53 + 1, 1<<54 + 3, 1<<54 + 5, 1<<63 + 1025, ^uint(0)} {
		for _, width := range []int{64, 65, 128} {
			bits := make([]bool, width)
			for i := range bits {
				bits[width-1-i] = n>>i&1 != 0
			}
			got, err := value.Number(bits)
			if err != nil || got != float64(n) {
				t.Errorf("width=%d n=%d: got %.0f, %v; want %.0f", width, n, got, err, float64(n))
			}
		}
	}
}

func TestNumberWideBits(t *testing.T) {
	for _, power := range []int{64, 1023, 1024} {
		bits := make([]bool, power+1)
		bits[0] = true
		got, err := value.Number(bits)
		if want := math.Ldexp(1, power); err != nil || got != want {
			t.Errorf("2^%d: got %v, %v; want %v", power, got, err, want)
		}
	}
}
