package value_test

import (
	"fmt"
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
