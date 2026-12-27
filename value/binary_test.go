package value_test

import (
	"fmt"
	"math"
	"reflect"
	"testing"

	"github.com/itsubaki/qasm/angle"
	"github.com/itsubaki/qasm/value"
)

func ExampleBinary() {
	result, err := value.Binary("**", int64(2), int64(-1))
	if err != nil {
		panic(err)
	}

	fmt.Println(result)

	// Output:
	// 0.5
}

func TestBinary(t *testing.T) {
	cases := []struct {
		name  string
		op    string
		left  any
		right any
		want  any
	}{
		{
			name:  "nativeIntSum",
			op:    "+",
			left:  1,
			right: 2,
			want:  3,
		},
		{
			name:  "unsignedBaseNegativeExponent",
			op:    "**",
			left:  uint(2),
			right: int64(-1),
			want:  0.5,
		},
		{
			name:  "wideBitRegisters",
			op:    ">",
			left:  append([]bool{true}, make([]bool, 64)...),
			right: make([]bool, 65),
			want:  true,
		},
		{
			name:  "unsignedPower",
			op:    "**",
			left:  uint(3),
			right: uint(4),
			want:  uint(81),
		},
		{
			name:  "mixedWidthAngleAddition",
			op:    "+",
			left:  angle.New(2, math.Pi),
			right: angle.New(4, math.Pi),
			want: &angle.Angle{
				Bits:      4,
				K:         0,
				BitString: "0000",
			},
		},
		{
			name:  "integerTimesAngle",
			op:    "*",
			left:  uint(3),
			right: angle.New(2, math.Pi/2),
			want: &angle.Angle{
				Bits:      2,
				K:         3,
				BitString: "11",
			},
		},
		{
			name:  "anglePlusFloat",
			op:    "+",
			left:  angle.New(4, math.Pi),
			right: 0.5,
			want:  math.Pi + 0.5,
		},
		{
			name:  "negativeExponent",
			op:    "**",
			left:  int64(2),
			right: int64(-1),
			want:  0.5,
		},
		{
			name:  "integerPower",
			op:    "**",
			left:  int64(3),
			right: int64(2),
			want:  int64(9),
		},
		{
			name:  "unsignedLeft",
			op:    "+",
			left:  uint(2),
			right: int64(1),
			want:  uint(3),
		},
		{
			name:  "unsignedRight",
			op:    "-",
			left:  int64(3),
			right: uint(1),
			want:  uint(2),
		},
		{
			name:  "bitVectorEqualsInteger",
			op:    "==",
			left:  []bool{true, false},
			right: int64(2),
			want:  true,
		},
	}

	for _, c := range cases {
		got, err := value.Binary(c.op, c.left, c.right)
		if err != nil {
			t.Errorf("%s: Binary(%q, %v, %v): %v", c.name, c.op, c.left, c.right, err)
			continue
		}

		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Binary(%q, %v, %v) = %v (%T), want %v (%T)", c.name, c.op, c.left, c.right, got, got, c.want, c.want)
		}
	}
}
