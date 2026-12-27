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
	type want struct {
		K         uint
		BitString string
		Radian    float64
	}

	cases := []struct {
		name   string
		bits   uint
		radian float64
		want   want
	}{
		{
			name:   "halfTurn",
			bits:   4,
			radian: math.Pi,
			want: want{
				K:         8,
				BitString: "1000",
				Radian:    math.Pi,
			},
		},
		{
			name:   "roundUpToFullTurn",
			bits:   3,
			radian: 2*math.Pi - 0.01,
			want: want{
				K:         0,
				BitString: "000",
				Radian:    0,
			},
		},
		{
			name:   "smallNegative",
			bits:   3,
			radian: -0.01,
			want: want{
				K:         0,
				BitString: "000",
				Radian:    0,
			},
		},
		{
			name:   "smallestNegative",
			bits:   3,
			radian: -math.SmallestNonzeroFloat64,
			want: want{
				K:         0,
				BitString: "000",
				Radian:    0,
			},
		},
	}

	for _, c := range cases {
		if a := angle.New(c.bits, c.radian); a.K != c.want.K || a.BitString != c.want.BitString || a.Radian() != c.want.Radian {
			t.Errorf("%s: bits=%d radian=%v: got=%v, want K=%d bits=%s radian=%v", c.name, c.bits, c.radian, a, c.want.K, c.want.BitString, c.want.Radian)
		}
	}
}

func TestAngle_Neg(t *testing.T) {
	for _, c := range []struct {
		bits, k, want uint
	}{
		{1, 0, 0},
		{1, 1, 1},
		{4, 1, 15},
		{4, 15, 1},
		{64, 1, math.MaxUint64},
	} {
		a := &angle.Angle{
			Bits: c.bits,
			K:    c.k,
		}

		got := a.Neg()
		if got.Bits != c.bits || got.K != c.want || got.BitString != fmt.Sprintf("%0*b", c.bits, c.want) {
			t.Errorf("Neg(%d, %d) = %v, want %d", c.bits, c.k, got, c.want)
		}
	}
}

func TestAngle_Compare(t *testing.T) {
	half := angle.New(1, math.Pi)
	for _, c := range []struct {
		k    uint
		want int
	}{
		{1<<63 - 1, -1},
		{1 << 63, 0},
		{1<<63 + 1, 1},
	} {
		a := &angle.Angle{
			Bits: 64,
			K:    c.k,
		}

		if a.Compare(half) != c.want || half.Compare(a) != -c.want {
			t.Errorf("Compare(%d, half turn) = %d, want %d", c.k, a.Compare(half), c.want)
		}
	}
}

func TestAngle_Resize(t *testing.T) {
	for _, c := range []struct {
		from, to, k, want uint
	}{
		{4, 8, 3, 48},
		{4, 3, 5, 2},
		{4, 3, 7, 4},
		{4, 3, 15, 0},
		{64, 63, math.MaxUint64 - 2, 1<<63 - 2},
		{64, 1, 1<<62 + 1, 1},
	} {
		a := &angle.Angle{
			Bits: c.from,
			K:    c.k,
		}

		got := a.Resize(c.to)
		if got.Bits != c.to || got.K != c.want || got.BitString != fmt.Sprintf("%0*b", c.to, c.want) {
			t.Errorf("Resize(%d to %d, %d) = %v, want %d", c.from, c.to, c.k, got, c.want)
		}
	}
}
