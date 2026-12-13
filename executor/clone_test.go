package executor_test

import (
	"reflect"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
)

func TestExecutor_CloneSession(t *testing.T) {
	cases := []struct {
		name                  string
		first                 string
		next                  string
		wantVariables         map[string]any
		wantClbits            map[string][]bool
		wantOriginalVariables map[string]any
		wantOriginalClbits    map[string][]bool
	}{
		{
			name: "shared scalar bit",
			first: `
				bit b = true;
				def clear() { b = false; }
			`,
			next: `clear();`,
			wantClbits: map[string][]bool{
				"b": {
					false,
				},
			},
			wantOriginalVariables: map[string]any{},
			wantOriginalClbits: map[string][]bool{
				"b": {true},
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
			wantClbits: map[string][]bool{
				"b": {
					false,
					true,
				},
				"observed": {
					false,
					true,
				},
			},
			wantOriginalVariables: map[string]any{},
			wantOriginalClbits: map[string][]bool{
				"b": {true, false},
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
			wantVariables: map[string]any{
				"a": []any{
					int64(2),
					int64(2),
				},
				"observed": int64(2),
			},
			wantOriginalVariables: map[string]any{
				"a": []any{int64(1), int64(2)},
			},
			wantOriginalClbits: map[string][]bool{},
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
			wantVariables: map[string]any{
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
			wantOriginalVariables: map[string]any{
				"a": []any{
					[]any{int64(1), int64(2)},
					[]any{int64(3), int64(4)},
				},
			},
			wantOriginalClbits: map[string][]bool{},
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
			wantVariables: map[string]any{
				"calls":    int64(3),
				"observed": int64(3),
			},
			wantOriginalVariables: map[string]any{
				"calls": int64(0),
			},
			wantOriginalClbits: map[string][]bool{},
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
			wantVariables: map[string]any{
				"calls":    int64(5),
				"observed": true,
			},
			wantOriginalVariables: map[string]any{
				"calls": int64(0),
			},
			wantOriginalClbits: map[string][]bool{},
		},
	}

	for _, c := range cases {
		var compiled compiler.Session
		session := executor.NewSession()
		if _, err := executeFragment(&compiled, session, c.first); err != nil {
			t.Fatalf("%s: setup: %v", c.name, err)
		}

		cloned := executor.CloneSession(session)
		result, err := executeFragment(&compiled, cloned, c.next)
		if err != nil {
			t.Fatalf("%s: execute clone: %v", c.name, err)
		}

		for name, want := range c.wantVariables {
			if got := result.Variables[name]; !reflect.DeepEqual(got, want) {
				t.Errorf("%s: variable %s=%v, want=%v", c.name, name, got, want)
			}
		}

		for name, want := range c.wantClbits {
			if got := result.Clbits[name]; !reflect.DeepEqual(got, want) {
				t.Errorf("%s: clbits %s=%v, want=%v", c.name, name, got, want)
			}
		}

		original := session.Result()
		if got := original.Variables; !reflect.DeepEqual(got, c.wantOriginalVariables) {
			t.Errorf("%s: original variables=%v, want=%v", c.name, got, c.wantOriginalVariables)
		}

		if got := original.Clbits; !reflect.DeepEqual(got, c.wantOriginalClbits) {
			t.Errorf("%s: original clbits=%v, want=%v", c.name, got, c.wantOriginalClbits)
		}
	}
}
