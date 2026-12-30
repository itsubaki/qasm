package value_test

import (
	"fmt"
	"math"
	"reflect"
	"testing"

	"github.com/itsubaki/qasm/internal/value"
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

func ExampleValue_Div() {
	a, b := value.New(1), value.New(0)
	_, err := a.Div(b)
	fmt.Println(err)

	// Output:
	// division by zero
}

func TestPromote(t *testing.T) {
	type want struct {
		Left  any
		Right any
	}

	cases := []struct {
		name string
		a    any
		b    any
		want want
	}{
		{
			name: "int(1) and int64(2)",
			a:    int(1),
			b:    int64(2),
			want: want{
				Left:  int64(1),
				Right: int64(2),
			},
		},
		{
			name: "int(1) and float64(2.0)",
			a:    int(1),
			b:    float64(2.0),
			want: want{
				Left:  float64(1.0),
				Right: float64(2.0),
			},
		},
		{
			name: "int64(1) and int(2)",
			a:    int64(1),
			b:    int(2),
			want: want{
				Left:  int64(1),
				Right: int64(2),
			},
		},
		{
			name: "int64(1) and int64(2)",
			a:    int64(1),
			b:    int64(2),
			want: want{
				Left:  int64(1),
				Right: int64(2),
			},
		},
		{
			name: "int64(1) and float64(2)",
			a:    int64(1),
			b:    float64(2),
			want: want{
				Left:  float64(1),
				Right: float64(2),
			},
		},
		{
			name: "float64(1) and int(2)",
			a:    float64(1),
			b:    int(2),
			want: want{
				Left:  float64(1),
				Right: float64(2),
			},
		},
		{
			name: "float64(1) and int64(2)",
			a:    float64(1),
			b:    int64(2),
			want: want{
				Left:  float64(1),
				Right: float64(2),
			},
		},
		{
			name: "float64(1) and float64(2)",
			a:    float64(1),
			b:    float64(2),
			want: want{
				Left:  float64(1),
				Right: float64(2),
			},
		},
		{
			name: "unsigned left operand",
			a:    uint(2),
			b:    1.5,
			want: want{
				Left:  2.0,
				Right: 1.5,
			},
		},
		{
			name: "unsigned right operand",
			a:    1.5,
			b:    uint(2),
			want: want{
				Left:  1.5,
				Right: 2.0,
			},
		},
	}

	for _, c := range cases {
		v, w, err := value.Promote(value.New(c.a), value.New(c.b))
		if err != nil {
			t.Errorf("%s: Promote(%v, %v): %v", c.name, c.a, c.b, err)
			continue
		}

		if got := v.Value(); got != c.want.Left {
			t.Errorf("%s: Promote(%v, %v) left = %v (%T), want %v (%T)", c.name, c.a, c.b, got, got, c.want.Left, c.want.Left)
		}

		if got := w.Value(); got != c.want.Right {
			t.Errorf("%s: Promote(%v, %v) right = %v (%T), want %v (%T)", c.name, c.a, c.b, got, got, c.want.Right, c.want.Right)
		}
	}
}

func TestPromote_unsupportedTypes(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
	}{
		{
			name: "complex(1, 2) and 1",
			a:    complex(1, 2),
			b:    1,
		},
		{
			name: "boolean and integer",
			a:    true,
			b:    1,
		},
	}

	for _, c := range cases {
		if _, _, err := value.Promote(value.New(c.a), value.New(c.b)); err == nil {
			t.Errorf("%s: Promote(%v, %v) returned nil error", c.name, c.a, c.b)
		}
	}
}

func TestValue_Add(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
		want any
	}{
		{
			name: "int(1) + int(2)",
			a:    int(1),
			b:    int(2),
			want: int(3),
		},
		{
			name: "int(1) + int64(2)",
			a:    int(1),
			b:    int64(2),
			want: int64(3),
		},
		{
			name: "int(1) + float64(2)",
			a:    int(1),
			b:    float64(2),
			want: float64(3),
		},
		{
			name: "uint(1) + uint(2)",
			a:    uint(1),
			b:    uint(2),
			want: uint(3),
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		v, err := a.Add(b)
		if err != nil {
			t.Errorf("%s: Value(%v).Add(%v): %v", c.name, c.a, c.b, err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("%s: Value(%v).Add(%v) = %v (%T), want %v (%T)", c.name, c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValue_Add_unsupportedTypes(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
	}{
		{
			name: "complex(1, 2) + 1",
			a:    complex(1, 2),
			b:    1,
		},
		{
			name: "true + true",
			a:    true,
			b:    true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		if _, err := a.Add(b); err == nil {
			t.Errorf("%s: Value(%v).Add(%v) returned nil error", c.name, c.a, c.b)
		}
	}
}

func TestValue_Sub(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
		want any
	}{
		{
			name: "int(1) - int(2)",
			a:    int(1),
			b:    int(2),
			want: int(-1),
		},
		{
			name: "int(1) - int64(2)",
			a:    int(1),
			b:    int64(2),
			want: int64(-1),
		},
		{
			name: "int(1) - float64(2)",
			a:    int(1),
			b:    float64(2),
			want: float64(-1),
		},
		{
			name: "uint(3) - uint(2)",
			a:    uint(3),
			b:    uint(2),
			want: uint(1),
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		v, err := a.Sub(b)
		if err != nil {
			t.Errorf("%s: Value(%v).Sub(%v): %v", c.name, c.a, c.b, err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("%s: Value(%v).Sub(%v) = %v (%T), want %v (%T)", c.name, c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValue_Sub_unsupportedTypes(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
	}{
		{
			name: "complex(1, 2) - 1",
			a:    complex(1, 2),
			b:    1,
		},
		{
			name: "true - true",
			a:    true,
			b:    true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		if _, err := a.Sub(b); err == nil {
			t.Errorf("%s: Value(%v).Sub(%v) returned nil error", c.name, c.a, c.b)
		}
	}
}

func TestValue_Mul(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
		want any
	}{
		{
			name: "int(1) * int(2)",
			a:    int(1),
			b:    int(2),
			want: int(2),
		},
		{
			name: "int(1) * int64(2)",
			a:    int(1),
			b:    int64(2),
			want: int64(2),
		},
		{
			name: "int(1) * float64(2)",
			a:    int(1),
			b:    float64(2),
			want: float64(2),
		},
		{
			name: "uint(3) * uint(2)",
			a:    uint(3),
			b:    uint(2),
			want: uint(6),
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		v, err := a.Mul(b)
		if err != nil {
			t.Errorf("%s: Value(%v).Mul(%v): %v", c.name, c.a, c.b, err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("%s: Value(%v).Mul(%v) = %v (%T), want %v (%T)", c.name, c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValue_Mul_unsupportedTypes(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
	}{
		{
			name: "complex(1, 2) * 1",
			a:    complex(1, 2),
			b:    1,
		},
		{
			name: "true * true",
			a:    true,
			b:    true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		if _, err := a.Mul(b); err == nil {
			t.Errorf("%s: Value(%v).Mul(%v) returned nil error", c.name, c.a, c.b)
		}
	}
}

func TestValue_Div(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
		want any
	}{
		{
			name: "int(4) / int(2)",
			a:    int(4),
			b:    int(2),
			want: int(2),
		},
		{
			name: "int(4) / int64(2)",
			a:    int(4),
			b:    int64(2),
			want: int64(2),
		},
		{
			name: "int(4) / float64(2)",
			a:    int(4),
			b:    float64(2),
			want: float64(2),
		},
		{
			name: "uint(4) / uint(2)",
			a:    uint(4),
			b:    uint(2),
			want: uint(2),
		},
		{
			name: "positive float over zero",
			a:    1.0,
			b:    0,
			want: math.Inf(1),
		},
		{
			name: "negative integer over float zero",
			a:    -1,
			b:    0.0,
			want: math.Inf(-1),
		},
		{
			name: "negative zero divisor",
			a:    1.0,
			b:    math.Copysign(0, -1),
			want: math.Inf(-1),
		},
		{
			name: "zero over zero",
			a:    0.0,
			b:    0.0,
			want: math.NaN(),
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		v, err := a.Div(b)
		if err != nil {
			t.Errorf("%s: Value(%v).Div(%v): %v", c.name, c.a, c.b, err)
			continue
		}

		if expected, ok := c.want.(float64); ok && math.IsNaN(expected) {
			if got, ok := v.Value().(float64); !ok || !math.IsNaN(got) {
				t.Errorf("%s: Value(%v).Div(%v) = %v, want NaN", c.name, c.a, c.b, v.Value())
			}
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("%s: Value(%v).Div(%v) = %v (%T), want %v (%T)", c.name, c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValue_Div_invalid(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
	}{
		{
			name: "complex(1, 2) / 1",
			a:    complex(1, 2),
			b:    1,
		},
		{
			name: "true / true",
			a:    true,
			b:    true,
		},
		{
			name: "int(1) / int(0)",
			a:    int(1),
			b:    int(0),
		},
		{
			name: "int64(1) / int64(0)",
			a:    int64(1),
			b:    int64(0),
		},
		{
			name: "int(1) / int64(0)",
			a:    int(1),
			b:    int64(0),
		},
		{
			name: "int64(1) / int(0)",
			a:    int64(1),
			b:    int(0),
		},
		{
			name: "uint(1) / uint(0)",
			a:    uint(1),
			b:    uint(0),
		},
		{
			name: "int(0) / int(0)",
			a:    int(0),
			b:    int(0),
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		if _, err := a.Div(b); err == nil {
			t.Errorf("%s: Value(%v).Div(%v) returned nil error", c.name, c.a, c.b)
		}
	}
}

func TestValue_Mod(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
		want any
	}{
		{
			name: "int(4) % int(2)",
			a:    int(4),
			b:    int(2),
			want: int(0),
		},
		{
			name: "int(4) % int64(2)",
			a:    int(4),
			b:    int64(2),
			want: int64(0),
		},
		{
			name: "uint(13) % uint(3)",
			a:    uint(13),
			b:    uint(3),
			want: uint(1),
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		v, err := a.Mod(b)
		if err != nil {
			t.Errorf("%s: Value(%v).Mod(%v): %v", c.name, c.a, c.b, err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("%s: Value(%v).Mod(%v) = %v (%T), want %v (%T)", c.name, c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValue_Mod_invalid(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
	}{
		{
			name: "complex(1, 2) % 1",
			a:    complex(1, 2),
			b:    1,
		},
		{
			name: "true % true",
			a:    true,
			b:    true,
		},
		{
			name: "int(1) % int(0)",
			a:    int(1),
			b:    int(0),
		},
		{
			name: "int64(1) % int64(0)",
			a:    int64(1),
			b:    int64(0),
		},
		{
			name: "int(1) % int64(0)",
			a:    int(1),
			b:    int64(0),
		},
		{
			name: "int64(1) % int(0)",
			a:    int64(1),
			b:    int(0),
		},
		{
			name: "uint(1) % uint(0)",
			a:    uint(1),
			b:    uint(0),
		},
		{
			name: "int(0) % int(0)",
			a:    int(0),
			b:    int(0),
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		if _, err := a.Mod(b); err == nil {
			t.Errorf("%s: Value(%v).Mod(%v) returned nil error", c.name, c.a, c.b)
		}
	}
}

func TestValue_Pow(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
		want any
	}{
		{
			name: "uint(3) ** uint(2)",
			a:    uint(3),
			b:    uint(2),
			want: uint(9),
		},
		{
			name: "int(3) ** int(2)",
			a:    int(3),
			b:    int(2),
			want: int(9),
		},
		{
			name: "int(3) ** int64(2)",
			a:    int(3),
			b:    int64(2),
			want: int64(9),
		},
		{
			name: "int(3) ** float64(2)",
			a:    int(3),
			b:    float64(2),
			want: float64(9),
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		v, err := a.Pow(b)
		if err != nil {
			t.Errorf("%s: Value(%v).Pow(%v): %v", c.name, c.a, c.b, err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("%s: Value(%v).Pow(%v) = %v (%T), want %v (%T)", c.name, c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValue_Pow_unsupportedTypes(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
	}{
		{
			name: "complex(1, 2) ** 1",
			a:    complex(1, 2),
			b:    1,
		},
		{
			name: "true ** true",
			a:    true,
			b:    true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		if _, err := a.Pow(b); err == nil {
			t.Errorf("%s: Value(%v).Pow(%v) returned nil error", c.name, c.a, c.b)
		}
	}
}

func TestValue_Eq(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
		want bool
	}{
		{
			name: "true == true",
			a:    true,
			b:    true,
			want: true,
		},
		{
			name: "true == false",
			a:    true,
			b:    false,
			want: false,
		},
		{
			name: "equal after numeric promotion",
			a:    int64(2),
			b:    2.0,
			want: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		check := func(left, right *value.Value) {
			t.Helper()
			got, err := left.Eq(right)
			if err != nil {
				t.Errorf("%s: Value(%v).Eq(%v): %v", c.name, left.Value(), right.Value(), err)
				return
			}

			if got.Value() != c.want {
				t.Errorf("%s: Value(%v).Eq(%v) = %v (%T), want %v (%T)", c.name, left.Value(), right.Value(), got.Value(), got.Value(), c.want, c.want)
			}
		}

		check(a, b)
		check(b, a)
	}
}

func TestValue_Eq_unsupportedTypes(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
	}{
		{
			name: "complex(1, 2) == 1",
			a:    complex(1, 2),
			b:    1,
		},
		{
			name: "boolean and integer",
			a:    true,
			b:    1,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		if _, err := a.Eq(b); err == nil {
			t.Errorf("%s: Value(%v).Eq(%v) returned nil error", c.name, c.a, c.b)
		}

		if _, err := b.Eq(a); err == nil {
			t.Errorf("%s: Value(%v).Eq(%v) returned nil error", c.name, c.b, c.a)
		}
	}
}

func TestValue_NotEq(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
		want bool
	}{
		{
			name: "true != true",
			a:    true,
			b:    true,
			want: false,
		},
		{
			name: "int(4) != int(3)",
			a:    int(4),
			b:    int(3),
			want: true,
		},
		{
			name: "int(4) != int64(3)",
			a:    int(4),
			b:    int64(3),
			want: true,
		},
		{
			name: "int(4) != float64(3)",
			a:    int(4),
			b:    float64(3),
			want: true,
		},
		{
			name: "uint(4) != uint(3)",
			a:    uint(4),
			b:    uint(3),
			want: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		check := func(left, right *value.Value) {
			t.Helper()
			got, err := left.NotEq(right)
			if err != nil {
				t.Errorf("%s: Value(%v).NotEq(%v): %v", c.name, left.Value(), right.Value(), err)
				return
			}

			if got.Value() != c.want {
				t.Errorf("%s: Value(%v).NotEq(%v) = %v (%T), want %v (%T)", c.name, left.Value(), right.Value(), got.Value(), got.Value(), c.want, c.want)
			}
		}

		check(a, b)
		check(b, a)
	}
}

func TestValue_NotEq_unsupportedTypes(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
	}{
		{
			name: "complex(1, 2) != 1",
			a:    complex(1, 2),
			b:    1,
		},
		{
			name: "boolean and integer",
			a:    true,
			b:    1,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		if _, err := a.NotEq(b); err == nil {
			t.Errorf("%s: Value(%v).NotEq(%v) returned nil error", c.name, c.a, c.b)
		}

		if _, err := b.NotEq(a); err == nil {
			t.Errorf("%s: Value(%v).NotEq(%v) returned nil error", c.name, c.b, c.a)
		}
	}
}

func TestValue_LessThan(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
		want bool
	}{
		{
			name: "1 < 2",
			a:    1,
			b:    2,
			want: true,
		},
		{
			name: "1.5 < 2.5",
			a:    1.5,
			b:    2.5,
			want: true,
		},
		{
			name: "int(4) < int(8)",
			a:    int(4),
			b:    int(8),
			want: true,
		},
		{
			name: "int(4) < int64(8)",
			a:    int(4),
			b:    int64(8),
			want: true,
		},
		{
			name: "int(4) < float64(8)",
			a:    int(4),
			b:    float64(8),
			want: true,
		},
		{
			name: "uint(4) < uint(8)",
			a:    uint(4),
			b:    uint(8),
			want: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		v, err := a.LessThan(b)
		if err != nil {
			t.Errorf("%s: Value(%v).LessThan(%v): %v", c.name, c.a, c.b, err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("%s: Value(%v).LessThan(%v) = %v (%T), want %v (%T)", c.name, c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValue_LessThan_unsupportedTypes(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
	}{
		{
			name: "complex(1, 2) < 1",
			a:    complex(1, 2),
			b:    1,
		},
		{
			name: "true < true",
			a:    true,
			b:    true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		if _, err := a.LessThan(b); err == nil {
			t.Errorf("%s: Value(%v).LessThan(%v) returned nil error", c.name, c.a, c.b)
		}
	}
}

func TestValue_LessThanOrEqual(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
		want bool
	}{
		{
			name: "1 <= 2",
			a:    1,
			b:    2,
			want: true,
		},
		{
			name: "1.5 <= 2.5",
			a:    1.5,
			b:    2.5,
			want: true,
		},
		{
			name: "int(4) <= int(8)",
			a:    int(4),
			b:    int(8),
			want: true,
		},
		{
			name: "int(4) <= int64(8)",
			a:    int(4),
			b:    int64(8),
			want: true,
		},
		{
			name: "int(4) <= float64(8)",
			a:    int(4),
			b:    float64(8),
			want: true,
		},
		{
			name: "uint(4) <= uint(8)",
			a:    uint(4),
			b:    uint(8),
			want: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		v, err := a.LessThanOrEqual(b)
		if err != nil {
			t.Errorf("%s: Value(%v).LessThanOrEqual(%v): %v", c.name, c.a, c.b, err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("%s: Value(%v).LessThanOrEqual(%v) = %v (%T), want %v (%T)", c.name, c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValue_LessThanOrEqual_unsupportedTypes(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
	}{
		{
			name: "complex(1, 2) <= 1",
			a:    complex(1, 2),
			b:    1,
		},
		{
			name: "true <= true",
			a:    true,
			b:    true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		if _, err := a.LessThanOrEqual(b); err == nil {
			t.Errorf("%s: Value(%v).LessThanOrEqual(%v) returned nil error", c.name, c.a, c.b)
		}
	}
}

func TestValue_GreaterThan(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
		want bool
	}{
		{
			name: "1 > 2",
			a:    1,
			b:    2,
		},
		{
			name: "1.5 > 2.5",
			a:    1.5,
			b:    2.5,
		},
		{
			name: "int(4) > int(2)",
			a:    int(4),
			b:    int(2),
			want: true,
		},
		{
			name: "int(4) > int64(2)",
			a:    int(4),
			b:    int64(2),
			want: true,
		},
		{
			name: "int(4) > float64(2)",
			a:    int(4),
			b:    float64(2),
			want: true,
		},
		{
			name: "uint(4) > uint(2)",
			a:    uint(4),
			b:    uint(2),
			want: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		v, err := a.GreaterThan(b)
		if err != nil {
			t.Errorf("%s: Value(%v).GreaterThan(%v): %v", c.name, c.a, c.b, err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("%s: Value(%v).GreaterThan(%v) = %v (%T), want %v (%T)", c.name, c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValue_GreaterThan_unsupportedTypes(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
	}{
		{
			name: "complex(1, 2) > 1",
			a:    complex(1, 2),
			b:    1,
		},
		{
			name: "true > true",
			a:    true,
			b:    true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		if _, err := a.GreaterThan(b); err == nil {
			t.Errorf("%s: Value(%v).GreaterThan(%v) returned nil error", c.name, c.a, c.b)
		}
	}
}

func TestValue_GreaterThanOrEqual(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
		want bool
	}{
		{
			name: "4 >= 2",
			a:    4,
			b:    2,
			want: true,
		},
		{
			name: "4.5 >= 2.5",
			a:    4.5,
			b:    2.5,
			want: true,
		},
		{
			name: "int(4) >= int(2)",
			a:    int(4),
			b:    int(2),
			want: true,
		},
		{
			name: "int(4) >= int64(2)",
			a:    int(4),
			b:    int64(2),
			want: true,
		},
		{
			name: "int(4) >= float64(2)",
			a:    int(4),
			b:    float64(2),
			want: true,
		},
		{
			name: "uint(4) >= uint(2)",
			a:    uint(4),
			b:    uint(2),
			want: true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		v, err := a.GreaterThanOrEqual(b)
		if err != nil {
			t.Errorf("%s: Value(%v).GreaterThanOrEqual(%v): %v", c.name, c.a, c.b, err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("%s: Value(%v).GreaterThanOrEqual(%v) = %v (%T), want %v (%T)", c.name, c.a, c.b, got, got, c.want, c.want)
		}
	}
}

func TestValue_GreaterThanOrEqual_unsupportedTypes(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
	}{
		{
			name: "complex(1, 2) >= 1",
			a:    complex(1, 2),
			b:    1,
		},
		{
			name: "true >= true",
			a:    true,
			b:    true,
		},
	}

	for _, c := range cases {
		a, b := value.New(c.a), value.New(c.b)
		if _, err := a.GreaterThanOrEqual(b); err == nil {
			t.Errorf("%s: Value(%v).GreaterThanOrEqual(%v) returned nil error", c.name, c.a, c.b)
		}
	}
}

func TestValue_Int(t *testing.T) {
	cases := []struct {
		name string
		v    any
		want int
	}{
		{
			name: "int(4)",
			v:    int(4),
			want: 4,
		},
		{
			name: "int64(4)",
			v:    int64(4),
			want: 4,
		},
		{
			name: "float64(4.5)",
			v:    float64(4.5),
			want: 4,
		},
	}

	for _, c := range cases {
		v, err := value.New(c.v).Int()
		if err != nil {
			t.Errorf("%s: Value(%v).Int(): %v", c.name, c.v, err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("%s: Value(%v).Int() = %v (%T), want %v (%T)", c.name, c.v, got, got, c.want, c.want)
		}
	}
}

func TestValue_Int_unsupportedType(t *testing.T) {
	cases := []struct {
		name string
		v    any
	}{
		{
			name: "complex(1, 2)",
			v:    complex(1, 2),
		},
		{
			name: "true",
			v:    true,
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.v).Int(); err == nil {
			t.Errorf("%s: Value(%v).Int() returned nil error", c.name, c.v)
		}
	}
}

func TestValue_Int64(t *testing.T) {
	cases := []struct {
		name string
		v    any
		want int64
	}{
		{
			name: "int(4)",
			v:    int(4),
			want: int64(4),
		},
		{
			name: "int64(4)",
			v:    int64(4),
			want: int64(4),
		},
		{
			name: "float64(4.5)",
			v:    float64(4.5),
			want: int64(4),
		},
	}

	for _, c := range cases {
		v, err := value.New(c.v).Int64()
		if err != nil {
			t.Errorf("%s: Value(%v).Int64(): %v", c.name, c.v, err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("%s: Value(%v).Int64() = %v (%T), want %v (%T)", c.name, c.v, got, got, c.want, c.want)
		}
	}
}

func TestValue_Int64_unsupportedType(t *testing.T) {
	cases := []struct {
		name string
		v    any
	}{
		{
			name: "complex(1, 2)",
			v:    complex(1, 2),
		},
		{
			name: "true",
			v:    true,
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.v).Int64(); err == nil {
			t.Errorf("%s: Value(%v).Int64() returned nil error", c.name, c.v)
		}
	}
}

func TestValue_UInt(t *testing.T) {
	cases := []struct {
		name string
		v    any
		want uint
	}{
		{
			name: "int(4)",
			v:    int(4),
			want: uint(4),
		},
		{
			name: "int64(4)",
			v:    int64(4),
			want: uint(4),
		},
		{
			name: "float64(4.5)",
			v:    float64(4.5),
			want: uint(4),
		},
	}

	for _, c := range cases {
		v, err := value.New(c.v).UInt()
		if err != nil {
			t.Errorf("%s: Value(%v).UInt(): %v", c.name, c.v, err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("%s: Value(%v).UInt() = %v (%T), want %v (%T)", c.name, c.v, got, got, c.want, c.want)
		}
	}
}

func TestValue_UInt_unsupportedType(t *testing.T) {
	cases := []struct {
		name string
		v    any
	}{
		{
			name: "complex(1, 2)",
			v:    complex(1, 2),
		},
		{
			name: "true",
			v:    true,
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.v).UInt(); err == nil {
			t.Errorf("%s: Value(%v).UInt() returned nil error", c.name, c.v)
		}
	}
}

func TestValue_Float64(t *testing.T) {
	cases := []struct {
		name string
		v    any
		want float64
	}{
		{
			name: "int(4)",
			v:    int(4),
			want: 4.0,
		},
		{
			name: "int64(4)",
			v:    int64(4),
			want: 4.0,
		},
		{
			name: "float64(4.5)",
			v:    float64(4.5),
			want: 4.5,
		},
		{
			name: "uint(4)",
			v:    uint(4),
			want: 4.0,
		},
	}

	for _, c := range cases {
		v, err := value.New(c.v).Float64()
		if err != nil {
			t.Errorf("%s: Value(%v).Float64(): %v", c.name, c.v, err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("%s: Value(%v).Float64() = %v (%T), want %v (%T)", c.name, c.v, got, got, c.want, c.want)
		}
	}
}

func TestValue_Float64_unsupportedType(t *testing.T) {
	cases := []struct {
		name string
		v    any
	}{
		{
			name: "complex(1, 2)",
			v:    complex(1, 2),
		},
		{
			name: "true",
			v:    true,
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.v).Float64(); err == nil {
			t.Errorf("%s: Value(%v).Float64() returned nil error", c.name, c.v)
		}
	}
}

func TestValue_Negative(t *testing.T) {
	cases := []struct {
		name string
		v    any
		want any
	}{
		{
			name: "unsigned negation",
			v:    uint(3),
			want: ^uint(2),
		},
		{
			name: "int(4)",
			v:    int(4),
			want: int(-4),
		},
		{
			name: "int64(4)",
			v:    int64(4),
			want: int64(-4),
		},
		{
			name: "float64(4.5)",
			v:    float64(4.5),
			want: float64(-4.5),
		},
	}

	for _, c := range cases {
		v, err := value.New(c.v).Negative()
		if err != nil {
			t.Errorf("%s: Value(%v).Negative(): %v", c.name, c.v, err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("%s: Value(%v).Negative() = %v (%T), want %v (%T)", c.name, c.v, got, got, c.want, c.want)
		}
	}
}

func TestValue_Negative_unsupportedType(t *testing.T) {
	cases := []struct {
		name string
		v    any
	}{
		{
			name: "complex(1, 2)",
			v:    complex(1, 2),
		},
		{
			name: "true",
			v:    true,
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.v).Negative(); err == nil {
			t.Errorf("%s: Value(%v).Negative() returned nil error", c.name, c.v)
		}
	}
}

func TestValue_BitNot(t *testing.T) {
	cases := []struct {
		name string
		v    any
		want any
	}{
		{
			name: "true",
			v:    true,
			want: false,
		},
		{
			name: "false",
			v:    false,
			want: true,
		},
		{
			name: "uint(4)",
			v:    uint(4),
			want: ^uint(4),
		},
		{
			name: "int(4)",
			v:    int(4),
			want: int(^4),
		},
		{
			name: "int64(4)",
			v:    int64(4),
			want: int64(^4),
		},
		{
			name: "alternating bits",
			v:    []bool{true, false, true, false},
			want: []bool{false, true, false, true},
		},
		{
			name: "empty register",
			v:    []bool{},
			want: []bool{},
		},
	}

	for _, c := range cases {
		v, err := value.New(c.v).BitNot()
		if err != nil {
			t.Errorf("%s: Value(%v).BitNot(): %v", c.name, c.v, err)
			continue
		}

		if got := v.Value(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Value(%v).BitNot() = %v (%T), want %v (%T)", c.name, c.v, got, got, c.want, c.want)
		}
	}
}

func TestValue_BitNot_unsupportedType(t *testing.T) {
	cases := []struct {
		name string
		v    any
	}{
		{
			name: "complex(1, 2)",
			v:    complex(1, 2),
		},
		{
			name: "floating point",
			v:    1.5,
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.v).BitNot(); err == nil {
			t.Errorf("%s: Value(%v).BitNot() returned nil error", c.name, c.v)
		}
	}
}

func TestValue_BoolNot(t *testing.T) {
	cases := []struct {
		name string
		v    any
		want any
	}{
		{
			name: "true",
			v:    true,
			want: false,
		},
		{
			name: "false",
			v:    false,
			want: true,
		},
	}

	for _, c := range cases {
		v, err := value.New(c.v).BoolNot()
		if err != nil {
			t.Errorf("%s: Value(%v).BoolNot(): %v", c.name, c.v, err)
			continue
		}

		if got := v.Value(); got != c.want {
			t.Errorf("%s: Value(%v).BoolNot() = %v (%T), want %v (%T)", c.name, c.v, got, got, c.want, c.want)
		}
	}
}

func TestValue_BoolNot_unsupportedType(t *testing.T) {
	cases := []struct {
		name string
		v    any
	}{
		{
			name: "complex(1, 2)",
			v:    complex(1, 2),
		},
		{
			name: "int(4)",
			v:    int(4),
		},
		{
			name: "int64(4)",
			v:    int64(4),
		},
		{
			name: "float64(4.5)",
			v:    float64(4.5),
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.v).BoolNot(); err == nil {
			t.Errorf("%s: Value(%v).BoolNot() returned nil error", c.name, c.v)
		}
	}
}

func TestValue_Positive(t *testing.T) {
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
			t.Errorf("%s: Value(%v).Positive(): %v", c.name, c.v, err)
			continue
		}

		if got := result.Value(); got != c.want {
			t.Errorf("%s: Value(%v).Positive() = %v (%T), want=%v (%T)", c.name, c.v, got, got, c.want, c.want)
		}
	}
}

func TestValue_Positive_unsupportedType(t *testing.T) {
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
			t.Errorf("%s: Value(%v).Positive() returned nil error", c.name, c.v)
		}
	}
}
