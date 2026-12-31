package angle_test

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/itsubaki/qasm/angle"
)

func ExampleAngle() {
	a := angle.New(4, math.Pi)
	fmt.Println(a.Radian())

	fmt.Println("bits:", a.Bits)
	fmt.Println("bit string:", a.BitString())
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
		if a := angle.New(c.bits, c.radian); a.K != c.want.K || a.BitString() != c.want.BitString || a.Radian() != c.want.Radian {
			t.Errorf("%s: bits=%d radian=%v: got=%v, want K=%d bits=%s radian=%v", c.name, c.bits, c.radian, a, c.want.K, c.want.BitString, c.want.Radian)
		}
	}
}

func TestNeg(t *testing.T) {
	a := angle.FromK(4, 3)

	if got := a.Neg(); *got != *angle.FromK(4, 13) || a.K != 3 {
		t.Errorf("Neg got %v, operand %v", got, a)
	}

	if got := angle.FromK(4, 0).Neg(); got.K != 0 {
		t.Errorf("Neg of zero got %v", got)
	}
}

func TestArithmetic(t *testing.T) {
	a := angle.FromK(2, 3)
	b := angle.FromK(4, 5)

	for op, got := range map[string]*angle.Angle{
		"add": a.Add(b),
		"sub": b.Sub(a),
		"mul": a.MulInt(-2),
	} {
		want := map[string]angle.Angle{
			"add": {Bits: 4, K: 1},
			"sub": {Bits: 4, K: 9},
			"mul": {Bits: 2, K: 2},
		}
		if *got != want[op] {
			t.Errorf("%s: got %v, want %v", op, got, want[op])
		}
	}

	if a.K != 3 || b.K != 5 {
		t.Fatal("operands changed")
	}
}

func TestDivisionAndComparison(t *testing.T) {
	a := angle.FromK(2, 1)
	b := angle.FromK(4, 9)

	if a.Cmp(b) != -1 || b.Cmp(a) != 1 || a.Cmp(angle.FromK(4, 4)) != 0 {
		t.Error("incorrect comparison across widths")
	}

	if q, err := b.Div(a); err != nil || q != 2 {
		t.Errorf("Div got %v, %v", q, err)
	}

	if q, err := b.DivUint(2); err != nil || *q != *angle.FromK(4, 4) {
		t.Errorf("DivUint got %v, %v", q, err)
	}

	if _, err := a.Div(angle.FromK(4, 0)); err == nil {
		t.Error("Div accepted zero")
	}

	if _, err := a.DivUint(0); err == nil {
		t.Error("DivUint accepted zero")
	}
}

func TestBitwise(t *testing.T) {
	a := angle.FromK(4, 10)
	b := angle.FromK(4, 6)

	for _, tc := range []struct {
		op   func(*angle.Angle) (*angle.Angle, error)
		want uint
	}{
		{a.And, 2},
		{a.Or, 14},
		{a.Xor, 12},
	} {
		if got, err := tc.op(b); err != nil || *got != *angle.FromK(4, tc.want) {
			t.Errorf("got %v, %v, want K=%d", got, err, tc.want)
		}

		if _, err := tc.op(angle.FromK(3, 6)); err == nil {
			t.Error("accepted mismatched widths")
		}
	}

	if *a.Not() != *angle.FromK(4, 5) || *a.ShiftLeft(1) != *angle.FromK(4, 4) || *a.ShiftRight(2) != *angle.FromK(4, 2) {
		t.Error("unexpected complement or shift result")
	}
}

func TestNewAndResizeRounding(t *testing.T) {
	// At two bits, π/4 is halfway between K=0 and K=1.
	if got := angle.New(2, math.Pi/4); *got != *angle.FromK(2, 1) {
		t.Errorf("New got %v, want K=1", got)
	}
	if got := angle.New(3, math.Pi/4).Resize(2); *got != *angle.FromK(2, 0) {
		t.Errorf("Resize got %v, want K=0", got)
	}
}

func TestResizeSameWidth(t *testing.T) {
	a := angle.FromK(4, 5)
	b := a.Resize(a.Bits)
	if *b != *a {
		t.Fatalf("Resize got %v, want %v", b, a)
	}

	b.K = 0
	if a.K != 5 {
		t.Error("changing the resized angle changed the original")
	}
}

func TestResize(t *testing.T) {
	for _, tc := range []struct {
		k, width, want uint
	}{
		{3, 6, 12},
		{3, 4, 3},
		{5, 2, 1},
		{6, 2, 2},
		{10, 2, 2},
		{11, 2, 3},
		{14, 2, 0},
	} {
		a := angle.FromK(4, tc.k)
		if got := a.Resize(tc.width); *got != *angle.FromK(tc.width, tc.want) {
			t.Errorf("%v.Resize(%d) got %v, want K=%d", a, tc.width, got, tc.want)
		}
	}
}

func TestFromBools(t *testing.T) {
	for _, a := range []*angle.Angle{
		angle.FromK(1, 0),
		angle.FromK(4, 5),
		angle.FromK(64, 1<<63),
	} {
		if got, err := angle.FromBools(a.Bools()); err != nil || *got != *a {
			t.Errorf("round trip of %v got %v, %v", a, got, err)
		}
	}

	for _, width := range []int{0, 65} {
		if _, err := angle.FromBools(make([]bool, width)); err == nil {
			t.Errorf("accepted width %d", width)
		}
	}
}

func TestBools(t *testing.T) {
	a := angle.FromK(4, 5)
	if got := a.Bools(); !slices.Equal(got, []bool{false, true, false, true}) {
		t.Errorf("Bools got %v", got)
	}
}
