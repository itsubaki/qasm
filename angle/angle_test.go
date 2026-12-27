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
			name:   "negativeOneStep64",
			bits:   64,
			radian: -2 * math.Pi / (1 << 64),
			want: want{
				K:         math.MaxUint64,
				BitString: "1111111111111111111111111111111111111111111111111111111111111111",
				Radian:    2 * math.Pi,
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
	type want struct {
		K         uint
		BitString string
	}

	cases := []struct {
		bits, k uint
		want    want
	}{
		{
			bits: 1,
			k:    0,
			want: want{
				K:         0,
				BitString: "0",
			},
		},
		{
			bits: 1,
			k:    1,
			want: want{
				K:         1,
				BitString: "1",
			},
		},
		{
			bits: 4,
			k:    1,
			want: want{
				K:         15,
				BitString: "1111",
			},
		},
		{
			bits: 4,
			k:    15,
			want: want{
				K:         1,
				BitString: "0001",
			},
		},
		{
			bits: 64,
			k:    1,
			want: want{
				K:         math.MaxUint64,
				BitString: "1111111111111111111111111111111111111111111111111111111111111111",
			},
		},
	}

	for _, c := range cases {
		a := &angle.Angle{
			Bits: c.bits,
			K:    c.k,
		}

		got := a.Neg()
		if got.Bits != c.bits || got.K != c.want.K || got.BitString != c.want.BitString {
			t.Errorf("Neg(%d, %d) = %#v, want Bits=%d K=%d BitString=%q", c.bits, c.k, got, c.bits, c.want.K, c.want.BitString)
		}
	}
}

func TestAngle_Compare(t *testing.T) {
	cases := []struct {
		k    uint
		want int
	}{
		{
			k:    1<<63 - 1,
			want: -1,
		},
		{
			k:    1 << 63,
			want: 0,
		},
		{
			k:    1<<63 + 1,
			want: 1,
		},
	}

	for _, c := range cases {
		a := &angle.Angle{
			Bits: 64,
			K:    c.k,
		}
		half := angle.New(1, math.Pi)

		if got := a.Compare(half); got != c.want {
			t.Errorf("Compare(%d, half turn) = %d, want %d", c.k, got, c.want)
		}

		if got := half.Compare(a); got != -c.want {
			t.Errorf("Compare(half turn, %d) = %d, want %d", c.k, got, -c.want)
		}
	}
}

func TestAngle_Resize(t *testing.T) {
	type want struct {
		K         uint
		BitString string
	}

	cases := []struct {
		from, to, k uint
		want        want
	}{
		{
			from: 4,
			to:   8,
			k:    3,
			want: want{
				K:         48,
				BitString: "00110000",
			},
		},
		{
			from: 4,
			to:   3,
			k:    5,
			want: want{
				K:         2,
				BitString: "010",
			},
		},
		{
			from: 4,
			to:   3,
			k:    7,
			want: want{
				K:         4,
				BitString: "100",
			},
		},
		{
			from: 4,
			to:   3,
			k:    15,
			want: want{
				K:         0,
				BitString: "000",
			},
		},
		{
			from: 64,
			to:   63,
			k:    math.MaxUint64 - 2,
			want: want{
				K:         1<<63 - 2,
				BitString: "111111111111111111111111111111111111111111111111111111111111110",
			},
		},
		{
			from: 64,
			to:   1,
			k:    1<<62 + 1,
			want: want{
				K:         1,
				BitString: "1",
			},
		},
	}

	for _, c := range cases {
		a := &angle.Angle{
			Bits: c.from,
			K:    c.k,
		}

		got := a.Resize(c.to)
		if got.Bits != c.to || got.K != c.want.K || got.BitString != c.want.BitString {
			t.Errorf("Resize(%d to %d, %d) = %#v, want Bits=%d K=%d BitString=%q", c.from, c.to, c.k, got, c.to, c.want.K, c.want.BitString)
		}
	}
}
