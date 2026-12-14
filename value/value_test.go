package value_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/itsubaki/qasm/value"
)

func ExampleValue_Add() {
	a := value.New(1)
	b := value.New(2)

	sum, err := a.Add(b)
	if err != nil {
		panic(err)
	}

	fmt.Println(sum.Value())

	// Output:
	// 3
}

func ExampleValue_Positive() {
	result, err := value.New(-3).Positive()
	if err != nil {
		panic(err)
	}

	fmt.Println(result.Value())

	// Output:
	// -3
}

func TestPromote(t *testing.T) {
	cases := []struct {
		a any
		b any
		v any
		w any
	}{
		{
			a: int(1),
			b: int64(2),
			v: int64(1),
			w: int64(2),
		},
		{
			a: int(1),
			b: float64(2.0),
			v: float64(1.0),
			w: float64(2.0),
		},
		{
			a: int64(1),
			b: int(2),
			v: int64(1),
			w: int64(2),
		},
		{
			a: int64(1),
			b: int64(2),
			v: int64(1),
			w: int64(2),
		},
		{
			a: int64(1),
			b: float64(2),
			v: float64(1),
			w: float64(2),
		},
		{
			a: float64(1),
			b: int(2),
			v: float64(1),
			w: float64(2),
		},
		{
			a: float64(1),
			b: int64(2),
			v: float64(1),
			w: float64(2),
		},
		{
			a: float64(1),
			b: float64(2),
			v: float64(1),
			w: float64(2),
		},
	}

	for _, c := range cases {
		v, w, err := value.Promote(value.New(c.a), value.New(c.b))
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := v.Value(); got != c.v {
			t.Errorf("Promote(%v, %v) left = %v (%T), want %v (%T)", c.a, c.b, got, got, c.v, c.v)
		}

		if got := w.Value(); got != c.w {
			t.Errorf("Promote(%v, %v) right = %v (%T), want %v (%T)", c.a, c.b, got, got, c.w, c.w)
		}
	}
}

func TestPromote_unsignedFloat(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
		want [2]float64
	}{
		{
			name: "unsigned left operand",
			a:    uint(2),
			b:    1.5,
			want: [2]float64{
				2,
				1.5,
			},
		},
		{
			name: "unsigned right operand",
			a:    1.5,
			b:    uint(2),
			want: [2]float64{
				1.5,
				2,
			},
		},
	}

	for _, c := range cases {
		left, right, err := value.Promote(value.New(c.a), value.New(c.b))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got, ok := left.Value().(float64); !ok || got != c.want[0] {
			t.Errorf("%s: left=%v (%T), want=%v", c.name, left.Value(), left.Value(), c.want[0])
		}

		if got, ok := right.Value().(float64); !ok || got != c.want[1] {
			t.Errorf("%s: right=%v (%T), want=%v", c.name, right.Value(), right.Value(), c.want[1])
		}
	}
}

func TestPromote_invalid(t *testing.T) {
	cases := []struct {
		a any
		b any
	}{
		{
			a: complex(1, 2),
			b: 1,
		},
	}

	for _, c := range cases {
		if _, _, err := value.Promote(value.New(c.a), value.New(c.b)); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValueAdd(t *testing.T) {
	cases := []struct {
		a    any
		b    any
		want any
	}{
		{
			a:    int(1),
			b:    int(2),
			want: int(3),
		},
		{
			a:    int(1),
			b:    int64(2),
			want: int64(3),
		},
		{
			a:    int(1),
			b:    float64(2),
			want: float64(3),
		},
		{
			a:    uint(1),
			b:    uint(2),
			want: uint(3),
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		v, err := a.Add(b)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("Value(%v).Add(%v) = %v (%T), want %v (%T)", c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValueAdd_invalid(t *testing.T) {
	cases := []struct {
		a any
		b any
	}{
		{
			a: complex(1, 2),
			b: 1,
		},
		{
			a: true,
			b: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		if _, err := a.Add(b); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValueSub(t *testing.T) {
	cases := []struct {
		a    any
		b    any
		want any
	}{
		{
			a:    int(1),
			b:    int(2),
			want: int(-1),
		},
		{
			a:    int(1),
			b:    int64(2),
			want: int64(-1),
		},
		{
			a:    int(1),
			b:    float64(2),
			want: float64(-1),
		},
		{
			a:    uint(3),
			b:    uint(2),
			want: uint(1),
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		v, err := a.Sub(b)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("Value(%v).Sub(%v) = %v (%T), want %v (%T)", c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValueSub_invalid(t *testing.T) {
	cases := []struct {
		a any
		b any
	}{
		{
			a: complex(1, 2),
			b: 1,
		},
		{
			a: true,
			b: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		if _, err := a.Sub(b); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValueMul(t *testing.T) {
	cases := []struct {
		a    any
		b    any
		want any
	}{
		{
			a:    int(1),
			b:    int(2),
			want: int(2),
		},
		{
			a:    int(1),
			b:    int64(2),
			want: int64(2),
		},
		{
			a:    int(1),
			b:    float64(2),
			want: float64(2),
		},
		{
			a:    uint(3),
			b:    uint(2),
			want: uint(6),
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		v, err := a.Mul(b)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("Value(%v).Mul(%v) = %v (%T), want %v (%T)", c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValueMul_invalid(t *testing.T) {
	cases := []struct {
		a any
		b any
	}{
		{
			a: complex(1, 2),
			b: 1,
		},
		{
			a: true,
			b: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		if _, err := a.Mul(b); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValueDiv(t *testing.T) {
	cases := []struct {
		a    any
		b    any
		want any
	}{
		{
			a:    int(4),
			b:    int(2),
			want: int(2),
		},
		{
			a:    int(4),
			b:    int64(2),
			want: int64(2),
		},
		{
			a:    int(4),
			b:    float64(2),
			want: float64(2),
		},
		{
			a:    uint(4),
			b:    uint(2),
			want: uint(2),
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		v, err := a.Div(b)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("Value(%v).Div(%v) = %v (%T), want %v (%T)", c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func ExampleValue_Div() {
	a, b := value.New(1), value.New(0)

	_, err := a.Div(b)

	fmt.Println(err)

	// Output:
	// division by zero
}

func TestValueDiv_floatZeroDivisor(t *testing.T) {
	cases := []struct {
		a    any
		b    any
		want float64
	}{
		{
			a:    1.0,
			b:    0,
			want: math.Inf(1),
		},
		{
			a:    -1,
			b:    0.0,
			want: math.Inf(-1),
		},
		{
			a:    1.0,
			b:    math.Copysign(0, -1),
			want: math.Inf(-1),
		},
		{
			a:    0.0,
			b:    0.0,
			want: math.NaN(),
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		v, err := a.Div(b)
		if err != nil {
			t.Errorf("%v / %v: unexpected error: %v", c.a, c.b, err)
			continue
		}

		if got := v.Value().(float64); got != c.want && !(math.IsNaN(got) && math.IsNaN(c.want)) {
			t.Errorf("%v / %v: got=%v, want=%v", c.a, c.b, got, c.want)
		}
	}
}

func TestValueDiv_invalid(t *testing.T) {
	cases := []struct {
		a any
		b any
	}{
		{
			a: complex(1, 2),
			b: 1,
		},
		{
			a: true,
			b: true,
		},
		{
			a: int(1),
			b: int(0),
		},
		{
			a: int64(1),
			b: int64(0),
		},
		{
			a: int(1),
			b: int64(0),
		},
		{
			a: int64(1),
			b: int(0),
		},
		{
			a: uint(1),
			b: uint(0),
		},
		{
			a: int(0),
			b: int(0),
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		if _, err := a.Div(b); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValueMod(t *testing.T) {
	cases := []struct {
		a    any
		b    any
		want any
	}{
		{
			a:    int(4),
			b:    int(2),
			want: int(0),
		},
		{
			a:    int(4),
			b:    int64(2),
			want: int64(0),
		},
		{
			a:    uint(13),
			b:    uint(3),
			want: uint(1),
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		v, err := a.Mod(b)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("Value(%v).Mod(%v) = %v (%T), want %v (%T)", c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValueMod_invalid(t *testing.T) {
	cases := []struct {
		a any
		b any
	}{
		{
			a: complex(1, 2),
			b: 1,
		},
		{
			a: true,
			b: true,
		},
		{
			a: int(1),
			b: int(0),
		},
		{
			a: int64(1),
			b: int64(0),
		},
		{
			a: int(1),
			b: int64(0),
		},
		{
			a: int64(1),
			b: int(0),
		},
		{
			a: uint(1),
			b: uint(0),
		},
		{
			a: int(0),
			b: int(0),
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		if _, err := a.Mod(b); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValuePow(t *testing.T) {
	cases := []struct {
		a    any
		b    any
		want any
	}{
		{
			a:    int(3),
			b:    int(2),
			want: int(9),
		},
		{
			a:    int(3),
			b:    int64(2),
			want: int64(9),
		},
		{
			a:    int(3),
			b:    float64(2),
			want: float64(9),
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		v, err := a.Pow(b)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("Value(%v).Pow(%v) = %v (%T), want %v (%T)", c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValuePow_invalid(t *testing.T) {
	cases := []struct {
		a any
		b any
	}{
		{
			a: complex(1, 2),
			b: 1,
		},
		{
			a: true,
			b: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		if _, err := a.Pow(b); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValueEq(t *testing.T) {
	cases := []struct {
		a    any
		b    any
		want bool
	}{
		{
			a:    true,
			b:    true,
			want: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		got, err := a.Eq(b)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got.Value() != c.want {
			t.Errorf("got=%v, want=%v", got.Value(), c.want)
		}
	}
}

func TestValueEq_invalid(t *testing.T) {
	cases := []struct {
		a any
		b any
	}{
		{
			a: complex(1, 2),
			b: 1,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		if _, err := a.Eq(b); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValueNotEq(t *testing.T) {
	cases := []struct {
		a    any
		b    any
		want bool
	}{
		{
			a:    true,
			b:    true,
			want: false,
		},
		{
			a:    int(4),
			b:    int(3),
			want: true,
		},
		{
			a:    int(4),
			b:    int64(3),
			want: true,
		},
		{
			a:    int(4),
			b:    float64(3),
			want: true,
		},
		{
			a:    uint(4),
			b:    uint(3),
			want: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		v, err := a.NotEq(b)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("Value(%v).NotEq(%v) = %v (%T), want %v (%T)", c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValueNotEq_invalid(t *testing.T) {
	cases := []struct {
		a any
		b any
	}{
		{
			a: complex(1, 2),
			b: 1,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		if _, err := a.NotEq(b); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValueLessThan(t *testing.T) {
	cases := []struct {
		a    any
		b    any
		want bool
	}{
		{
			a:    1,
			b:    2,
			want: true,
		},
		{
			a:    1.5,
			b:    2.5,
			want: true,
		},
		{
			a:    int(4),
			b:    int(8),
			want: true,
		},
		{
			a:    int(4),
			b:    int64(8),
			want: true,
		},
		{
			a:    int(4),
			b:    float64(8),
			want: true,
		},
		{
			a:    uint(4),
			b:    uint(8),
			want: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		v, err := a.LessThan(b)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("Value(%v).LessThan(%v) = %v (%T), want %v (%T)", c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValueLessThan_invalid(t *testing.T) {
	cases := []struct {
		a any
		b any
	}{
		{
			a: complex(1, 2),
			b: 1,
		},
		{
			a: true,
			b: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		if _, err := a.LessThan(b); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValueLessThanOrEqual(t *testing.T) {
	cases := []struct {
		a    any
		b    any
		want bool
	}{
		{
			a:    1,
			b:    2,
			want: true,
		},
		{
			a:    1.5,
			b:    2.5,
			want: true,
		},
		{
			a:    int(4),
			b:    int(8),
			want: true,
		},
		{
			a:    int(4),
			b:    int64(8),
			want: true,
		},
		{
			a:    int(4),
			b:    float64(8),
			want: true,
		},
		{
			a:    uint(4),
			b:    uint(8),
			want: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		v, err := a.LessThanOrEqual(b)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("Value(%v).LessThanOrEqual(%v) = %v (%T), want %v (%T)", c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValueLessThanOrEqual_invalid(t *testing.T) {
	cases := []struct {
		a any
		b any
	}{
		{
			a: complex(1, 2),
			b: 1,
		},
		{
			a: true,
			b: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		if _, err := a.LessThanOrEqual(b); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValueGreaterThan(t *testing.T) {
	cases := []struct {
		a    any
		b    any
		want bool
	}{
		{
			a: 1,
			b: 2,
		},
		{
			a: 1.5,
			b: 2.5,
		},
		{
			a:    int(4),
			b:    int(2),
			want: true,
		},
		{
			a:    int(4),
			b:    int64(2),
			want: true,
		},
		{
			a:    int(4),
			b:    float64(2),
			want: true,
		},
		{
			a:    uint(4),
			b:    uint(2),
			want: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		v, err := a.GreaterThan(b)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("Value(%v).GreaterThan(%v) = %v (%T), want %v (%T)", c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValueGreaterThan_invalid(t *testing.T) {
	cases := []struct {
		a any
		b any
	}{
		{
			a: complex(1, 2),
			b: 1,
		},
		{
			a: true,
			b: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		if _, err := a.GreaterThan(b); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValueGreaterThanOrEqual(t *testing.T) {
	cases := []struct {
		a    any
		b    any
		want bool
	}{
		{
			a:    4,
			b:    2,
			want: true,
		},
		{
			a:    4.5,
			b:    2.5,
			want: true,
		},
		{
			a:    int(4),
			b:    int(2),
			want: true,
		},
		{
			a:    int(4),
			b:    int64(2),
			want: true,
		},
		{
			a:    int(4),
			b:    float64(2),
			want: true,
		},
		{
			a:    uint(4),
			b:    uint(2),
			want: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		v, err := a.GreaterThanOrEqual(b)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("Value(%v).GreaterThanOrEqual(%v) = %v (%T), want %v (%T)", c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValueGreaterThanOrEqual_invalid(t *testing.T) {
	cases := []struct {
		a any
		b any
	}{
		{
			a: complex(1, 2),
			b: 1,
		},
		{
			a: true,
			b: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)

		if _, err := a.GreaterThanOrEqual(b); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValueInt(t *testing.T) {
	cases := []struct {
		v    any
		want int
	}{
		{
			v:    int(4),
			want: 4,
		},
		{
			v:    int64(4),
			want: 4,
		},
		{
			v:    float64(4.5),
			want: 4,
		},
	}

	for _, c := range cases {
		v, err := value.New(c.v).Int()
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("Value(%v).Int() = %v (%T), want %v (%T)", c.v, got, got, c.want, c.want)
		}
	}
}

func TestValueInt_invalid(t *testing.T) {
	cases := []struct {
		v any
	}{
		{
			v: complex(1, 2),
		},
		{
			v: true,
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.v).Int(); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValueInt64(t *testing.T) {
	cases := []struct {
		v    any
		want int64
	}{
		{
			v:    int(4),
			want: int64(4),
		},
		{
			v:    int64(4),
			want: int64(4),
		},
		{
			v:    float64(4.5),
			want: int64(4),
		},
	}

	for _, c := range cases {
		v, err := value.New(c.v).Int64()
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("Value(%v).Int64() = %v (%T), want %v (%T)", c.v, got, got, c.want, c.want)
		}
	}
}

func TestValueInt64_invalid(t *testing.T) {
	cases := []struct {
		v any
	}{
		{
			v: complex(1, 2),
		},
		{
			v: true,
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.v).Int64(); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValueUInt(t *testing.T) {
	cases := []struct {
		v    any
		want uint
	}{
		{
			v:    int(4),
			want: uint(4),
		},
		{
			v:    int64(4),
			want: uint(4),
		},
		{
			v:    float64(4.5),
			want: uint(4),
		},
	}

	for _, c := range cases {
		v, err := value.New(c.v).UInt()
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("Value(%v).UInt() = %v (%T), want %v (%T)", c.v, got, got, c.want, c.want)
		}
	}
}

func TestValueUInt_invalid(t *testing.T) {
	cases := []struct {
		v any
	}{
		{
			v: complex(1, 2),
		},
		{
			v: true,
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.v).UInt(); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValueFloat64(t *testing.T) {
	cases := []struct {
		v    any
		want float64
	}{
		{
			v:    int(4),
			want: 4.0,
		},
		{
			v:    int64(4),
			want: 4.0,
		},
		{
			v:    float64(4.5),
			want: 4.5,
		},
		{
			v:    uint(4),
			want: 4.0,
		},
	}

	for _, c := range cases {
		v, err := value.New(c.v).Float64()
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("Value(%v).Float64() = %v (%T), want %v (%T)", c.v, got, got, c.want, c.want)
		}
	}
}

func TestValueFloat64_invalid(t *testing.T) {
	cases := []struct {
		v any
	}{
		{
			v: complex(1, 2),
		},
		{
			v: true,
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.v).Float64(); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValueNegative(t *testing.T) {
	cases := []struct {
		v    any
		want any
	}{
		{
			v:    int(4),
			want: int(-4),
		},
		{
			v:    int64(4),
			want: int64(-4),
		},
		{
			v:    float64(4.5),
			want: float64(-4.5),
		},
	}

	for _, c := range cases {
		v, err := value.New(c.v).Negative()
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("Value(%v).Negative() = %v (%T), want %v (%T)", c.v, got, got, c.want, c.want)
		}
	}
}

func TestValueNegative_invalid(t *testing.T) {
	cases := []struct {
		v any
	}{
		{
			v: complex(1, 2),
		},
		{
			v: true,
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.v).Negative(); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValueBitNot(t *testing.T) {
	cases := []struct {
		v    any
		want any
	}{
		{
			v:    true,
			want: false,
		},
		{
			v:    false,
			want: true,
		},
		{
			v:    uint(4),
			want: ^uint(4),
		},
		{
			v:    int(4),
			want: int(^4),
		},
		{
			v:    int64(4),
			want: int64(^4),
		},
	}

	for _, c := range cases {
		v, err := value.New(c.v).BitNot()
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("Value(%v).BitNot() = %v (%T), want %v (%T)", c.v, got, got, c.want, c.want)
		}
	}
}

func TestValueBitNot_invalid(t *testing.T) {
	cases := []struct {
		v any
	}{
		{
			v: complex(1, 2),
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.v).BitNot(); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValueBoolNot(t *testing.T) {
	cases := []struct {
		v    any
		want any
	}{
		{
			v:    true,
			want: false,
		},
	}

	for _, c := range cases {
		v, err := value.New(c.v).BoolNot()
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("Value(%v).BoolNot() = %v (%T), want %v (%T)", c.v, got, got, c.want, c.want)
		}
	}
}

func TestValueBoolNot_invalid(t *testing.T) {
	cases := []struct {
		v any
	}{
		{
			v: complex(1, 2),
		},
		{
			v: int(4),
		},
		{
			v: int64(4),
		},
		{
			v: float64(4.5),
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.v).BoolNot(); err == nil {
			t.Error("expected an error")
			continue
		}
	}
}

func TestValuePositive(t *testing.T) {
	cases := []struct {
		name string
		v    any
		want any
	}{
		{
			name: "int",
			v:    int(-2),
			want: int(-2),
		},
		{
			name: "int64",
			v:    int64(-3),
			want: int64(-3),
		},
		{
			name: "uint",
			v:    uint(4),
			want: uint(4),
		},
		{
			name: "float64",
			v:    -1.5,
			want: -1.5,
		},
		{
			name: "complex128",
			v:    complex(1, -2),
			want: complex(1, -2),
		},
	}

	for _, c := range cases {
		result, err := value.New(c.v).Positive()
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		if got := result.Value(); got != c.want {
			t.Errorf("%s: got=%v (%T), want=%v (%T)", c.name, got, got, c.want, c.want)
		}
	}
}

func TestValuePositive_invalid(t *testing.T) {
	cases := []struct {
		name string
		v    any
	}{
		{
			name: "bool",
			v:    true,
		},
		{
			name: "string",
			v:    "1",
		},
		{
			name: "bits",
			v:    []bool{true},
		},
		{
			name: "nil",
			v:    nil,
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.v).Positive(); err == nil {
			t.Errorf("%s: expected error", c.name)
		}
	}
}
