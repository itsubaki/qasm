package executor_test

import (
	"reflect"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
)

func TestCloneSession(t *testing.T) {
	type want struct {
		Variables         map[string]any
		Clbits            map[string][]bool
		OriginalVariables map[string]any
		OriginalClbits    map[string][]bool
	}

	cases := []struct {
		name  string
		first string
		next  string
		want  want
	}{
		{
			name: "shared scalar bit",
			first: `
				bit b = true;
				def clear() { b = false; }
			`,
			next: `clear();`,
			want: want{
				Clbits: map[string][]bool{
					"b": {
						false,
					},
				},
				OriginalVariables: map[string]any{},
				OriginalClbits: map[string][]bool{
					"b": {true},
				},
			},
		},
		{
			name: "register shared by definitions",
			first: `
				bit[2] b = "10";
				def update() { b[0] = false; b[1] = true; }
				def readBits() -> bit[2] { return b; }
			`,
			next: `update(); bit[2] observed = readBits();`,
			want: want{
				Clbits: map[string][]bool{
					"b": {
						false,
						true,
					},
					"observed": {
						false,
						true,
					},
				},
				OriginalVariables: map[string]any{},
				OriginalClbits: map[string][]bool{
					"b": {true, false},
				},
			},
		},
		{
			name: "array shared by definitions and mutable argument",
			first: `
				array[int, 2] a = {1, 2};
				def update(mutable array[int, 2] data) { data[0] += 1; }
				def change() { update(a); }
				def readFirst() -> int { return a[0]; }
			`,
			next: `change(); int observed = readFirst();`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						int64(2),
						int64(2),
					},
					"observed": int64(2),
				},
				OriginalVariables: map[string]any{
					"a": []any{int64(1), int64(2)},
				},
				OriginalClbits: map[string][]bool{},
			},
		},
		{
			name: "array cells shared with mutable column view",
			first: `
				array[int, 2, 2] a = {{1, 2}, {3, 4}};
				def update(mutable array[int, 2] column) {
					column[0] += 10;
					column[1] += 20;
				}
				def change() { update(a[0:1, 1]); }
			`,
			next: `change();`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						[]any{
							int64(1),
							int64(12),
						},
						[]any{
							int64(3),
							int64(24),
						},
					},
				},
				OriginalVariables: map[string]any{
					"a": []any{
						[]any{int64(1), int64(2)},
						[]any{int64(3), int64(4)},
					},
				},
				OriginalClbits: map[string][]bool{},
			},
		},
		{
			name: "scope cycle through recursive definition",
			first: `
				int calls;
				def visit(int depth) -> int {
					calls += 1;
					if (depth == 0) { return calls; }
					return visit(depth - 1);
				}
			`,
			next: `int observed = visit(2);`,
			want: want{
				Variables: map[string]any{
					"calls":    int64(3),
					"observed": int64(3),
				},
				OriginalVariables: map[string]any{
					"calls": int64(0),
				},
				OriginalClbits: map[string][]bool{},
			},
		},
		{
			name: "scope cycles through mutually recursive definitions",
			first: `
				int calls;
				def even(int n) -> bool {
					calls += 1;
					if (n == 0) { return true; }
					return odd(n - 1);
				}
				def odd(int n) -> bool {
					calls += 1;
					if (n == 0) { return false; }
					return even(n - 1);
				}
			`,
			next: `bool observed = even(4);`,
			want: want{
				Variables: map[string]any{
					"calls":    int64(5),
					"observed": true,
				},
				OriginalVariables: map[string]any{
					"calls": int64(0),
				},
				OriginalClbits: map[string][]bool{},
			},
		},
	}

	for _, c := range cases {
		var compiled compiler.Session
		session := executor.NewSession()

		setup, err := compiled.Compile(c.first)
		if err != nil {
			t.Fatalf("%s: compile setup: %v", c.name, err)
		}

		initial, err := session.Execute(setup)
		if err != nil {
			t.Fatalf("%s: setup: %v", c.name, err)
		}

		compiled.Retain(initial.Names)
		next, err := compiled.Compile(c.next)
		if err != nil {
			t.Fatalf("%s: compile next: %v", c.name, err)
		}

		cloned := executor.CloneSession(session)
		result, err := cloned.Execute(next)
		if err != nil {
			t.Fatalf("%s: execute clone: %v", c.name, err)
		}

		for name, expected := range c.want.Variables {
			if got := result.Variables[name]; !reflect.DeepEqual(got, expected) {
				t.Errorf("%s: variable %s=%v, want=%v", c.name, name, got, expected)
			}
		}

		for name, expected := range c.want.Clbits {
			if got := result.Clbits[name]; !reflect.DeepEqual(got, expected) {
				t.Errorf("%s: clbits %s=%v, want=%v", c.name, name, got, expected)
			}
		}

		original := session.Result()
		if got := original.Variables; !reflect.DeepEqual(got, c.want.OriginalVariables) {
			t.Errorf("%s: original variables=%v, want=%v", c.name, got, c.want.OriginalVariables)
		}

		if got := original.Clbits; !reflect.DeepEqual(got, c.want.OriginalClbits) {
			t.Errorf("%s: original clbits=%v, want=%v", c.name, got, c.want.OriginalClbits)
		}
	}
}
