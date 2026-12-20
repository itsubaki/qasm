package angle_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/itsubaki/qasm/angle"
)

func ExampleAngle() {
	a := angle.New(4, math.Pi)

	fmt.Println(a.Radian())

	fmt.Println("bits:", a.Bits)
	fmt.Println("bit string:", a.BitString)
	fmt.Println("k:", a.K)
	fmt.Println(a)

	// Output:
	// 3.141592653589793
	// bits: 4
	// bit string: 1000
	// k: 8
	// 3.141592653589793(8,1000)
}

func TestMod2Pi(t *testing.T) {
	cases := []struct {
		name   string
		radian float64
		want   float64
	}{
		{
			name:   "aboveFullTurn",
			radian: 3 * math.Pi,
			want:   math.Pi,
		},
		{
			name:   "negativeQuarterTurn",
			radian: -math.Pi / 2,
			want:   3 * math.Pi / 2,
		},
	}

	for _, c := range cases {
		if got := angle.Mod2Pi(c.radian); got != c.want {
			t.Errorf("%s: Mod2Pi(%f) = %f, want %f", c.name, c.radian, got, c.want)
		}
	}
}

func TestNew(t *testing.T) {
	cases := []struct {
		name       string
		bits       uint
		radian     float64
		wantK      uint
		wantBits   string
		wantRadian float64
	}{
		{
			name:       "halfTurn",
			bits:       4,
			radian:     math.Pi,
			wantK:      8,
			wantBits:   "1000",
			wantRadian: math.Pi,
		},
		{
			name:       "roundUpToFullTurn",
			bits:       3,
			radian:     2*math.Pi - 0.01,
			wantK:      0,
			wantBits:   "000",
			wantRadian: 0,
		},
		{
			name:       "smallNegative",
			bits:       3,
			radian:     -0.01,
			wantK:      0,
			wantBits:   "000",
			wantRadian: 0,
		},
		{
			name:       "smallestNegative",
			bits:       3,
			radian:     -math.SmallestNonzeroFloat64,
			wantK:      0,
			wantBits:   "000",
			wantRadian: 0,
		},
	}

	for _, c := range cases {
		if a := angle.New(c.bits, c.radian); a.K != c.wantK || a.BitString != c.wantBits || a.Radian() != c.wantRadian {
			t.Errorf("%s: bits=%d radian=%v: got=%v, want K=%d bits=%s radian=%v", c.name, c.bits, c.radian, a, c.wantK, c.wantBits, c.wantRadian)
		}
	}
}
