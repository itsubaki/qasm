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
			name: "capturedConstantAndFunction",
			first: `
				const int n = 2;
				def count(int i) -> int {
					if (i == 0) { return n; }
					return count(i-1) + 1;
				}
				def total() -> int { return count(3); }
			`,
			next: `int observed = total();`,
			want: want{
				Variables: map[string]any{
					"n":        int64(2),
					"observed": int64(5),
				},
				OriginalVariables: map[string]any{
					"n": int64(2),
				},
				OriginalClbits: map[string][]bool{},
			},
		},
		{
			name: "shared scalar bit",
			first: `
				bit b = true;
				def clear(bit b) -> bit { b = false; return b; }
			`,
			next: `b = clear(b);`,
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
				def update(bit[2] b) -> bit[2] { b[0] = false; b[1] = true; return b; }
				def readBits(bit[2] b) -> bit[2] { return b; }
			`,
			next: `b = update(b); bit[2] observed = readBits(b);`,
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
				def change(mutable array[int, 2] a) { update(a); }
				def readFirst(readonly array[int, 2] a) -> int { return a[0]; }
			`,
			next: `change(a); int observed = readFirst(a);`,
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
				def change(mutable array[int, 2, 2] a) { update(a[0:1, 1]); }
			`,
			next: `change(a);`,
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
				array[int, 1] calls = {0};
				def visit(mutable array[int, 1] calls, int depth) -> int {
					calls[0] += 1;
					if (depth == 0) { return calls[0]; }
					return visit(calls, depth - 1);
				}
			`,
			next: `int observed = visit(calls, 2);`,
			want: want{
				Variables: map[string]any{
					"calls":    []any{int64(3)},
					"observed": int64(3),
				},
				OriginalVariables: map[string]any{
					"calls": []any{int64(0)},
				},
				OriginalClbits: map[string][]bool{},
			},
		},
		{
			name: "recursive definition calling an earlier function",
			first: `
				array[int, 1] calls = {0};
				def count(mutable array[int, 1] calls) { calls[0] += 1; }
				def even(mutable array[int, 1] calls, int n) -> bool {
					count(calls);
					if (n == 0) { return true; }
					return !even(calls, n - 1);
				}
			`,
			next: `bool observed = even(calls, 4);`,
			want: want{
				Variables: map[string]any{
					"calls":    []any{int64(5)},
					"observed": true,
				},
				OriginalVariables: map[string]any{
					"calls": []any{int64(0)},
				},
				OriginalClbits: map[string][]bool{},
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var compiled compiler.Session
			setup, err := compiled.Compile(c.first)
			if err != nil {
				t.Fatalf("compile setup: %v", err)
			}

			session := executor.NewSession()
			initial, err := session.Execute(setup)
			if err != nil {
				t.Fatalf("setup: %v", err)
			}

			compiled.Retain(initial.Names)
			next, err := compiled.Compile(c.next)
			if err != nil {
				t.Fatalf("compile next: %v", err)
			}

			cloned := executor.CloneSession(session)
			result, err := cloned.Execute(next)
			if err != nil {
				t.Fatalf("execute clone: %v", err)
			}

			for name, expected := range c.want.Variables {
				if got := result.Variables[name]; !reflect.DeepEqual(got, expected) {
					t.Errorf("variable %s=%v, want=%v", name, got, expected)
				}
			}

			for name, expected := range c.want.Clbits {
				if got := result.Clbits[name]; !reflect.DeepEqual(got, expected) {
					t.Errorf("clbits %s=%v, want=%v", name, got, expected)
				}
			}

			original := session.Result()
			if got := original.Variables; !reflect.DeepEqual(got, c.want.OriginalVariables) {
				t.Errorf("original variables=%v, want=%v", got, c.want.OriginalVariables)
			}

			if got := original.Clbits; !reflect.DeepEqual(got, c.want.OriginalClbits) {
				t.Errorf("original clbits=%v, want=%v", got, c.want.OriginalClbits)
			}
		})
	}
}
