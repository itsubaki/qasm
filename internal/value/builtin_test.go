package value_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/itsubaki/qasm/internal/value"
)

func ExampleBuiltin() {
	result, err := value.Builtin("sqrt", 4.0)
	if err != nil {
		panic(err)
	}

	fmt.Println(result)
	// Output:
	// 2
}

func TestBuiltin(t *testing.T) {
	cases := []struct {
		name string
		args []any
		want any
	}{
		{
			name: "popcount",
			args: []any{[]bool{true, false, true, true}},
			want: uint(3),
		},
		{
			name: "popcount",
			args: []any{value.Bit(true)},
			want: uint(1),
		},
		{
			name: "sqrt",
			args: []any{int64(9)},
			want: 3.0,
		},
		{
			name: "mod",
			args: []any{int64(5), int64(2)},
			want: int64(1),
		},
		{
			name: "mod",
			args: []any{5.5, int64(2)},
			want: 1.5,
		},
	}

	for _, c := range cases {
		got, err := value.Builtin(c.name, c.args...)
		if err != nil {
			t.Errorf("Builtin(%q, %v): %v", c.name, c.args, err)
			continue
		}

		if got != c.want {
			t.Errorf("Builtin(%q, %v) = %v (%T), want %v (%T)", c.name, c.args, got, got, c.want, c.want)
		}
	}
}

func TestBuiltin_rotation(t *testing.T) {
	cases := []struct {
		name     string
		distance int64
		want     []bool
	}{
		{
			name:     "rotl",
			distance: 1,
			want:     []bool{false, false, true, true},
		},
		{
			name:     "rotr",
			distance: 1,
			want:     []bool{true, true, false, false},
		},
		{
			name:     "rotl",
			distance: -5,
			want:     []bool{true, true, false, false},
		},
		{
			name:     "rotr",
			distance: 4,
			want:     []bool{true, false, false, true},
		},
	}

	for _, c := range cases {
		input := []bool{true, false, false, true}
		before := slices.Clone(input)

		v, err := value.Builtin(c.name, input, c.distance)
		if err != nil {
			t.Errorf("Builtin(%q, %v, %d): %v", c.name, before, c.distance, err)
			continue
		}

		got, ok := v.([]bool)
		if !ok || !slices.Equal(got, c.want) {
			t.Errorf("Builtin(%q, %v, %d) = %v (%T), want %v", c.name, before, c.distance, v, v, c.want)
			continue
		}

		got[0] = !got[0]
		if !slices.Equal(input, before) {
			t.Errorf("Builtin(%q, %v, %d): input changed to %v", c.name, before, c.distance, input)
		}
	}
}

func TestBuiltin_invalid(t *testing.T) {
	cases := []struct {
		name string
		args []any
	}{
		{
			name: "sqrt",
			args: []any{-1.0},
		},
		{
			name: "sin",
			args: nil,
		},
		{
			name: "mod",
			args: []any{1.0},
		},
		{
			name: "mod",
			args: []any{1.0, 0.0},
		},
		{
			name: "popcount",
			args: nil,
		},
		{
			name: "rotl",
			args: []any{uint(3), int64(1)},
		},
		{
			name: "rotr",
			args: []any{[]bool{true}, 1.5},
		},
		{
			name: "unknown",
			args: []any{1.0},
		},
	}

	for _, c := range cases {
		if got, err := value.Builtin(c.name, c.args...); err == nil {
			t.Errorf("Builtin(%q, %v) = %v, want error", c.name, c.args, got)
		}
	}
}
