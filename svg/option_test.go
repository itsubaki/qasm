package svg_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/svg"
)

func ExampleWithMaxExpansion() {
	circuit, err := compiler.Compile(`qubit q; for int i in [1:3] { reset q; }`)
	if err != nil {
		panic(err)
	}

	layout, err := svg.NewLayout(circuit, svg.WithMaxExpansion(3))
	if err != nil {
		panic(err)
	}

	fmt.Println(len(layout.Ops()))

	// Output:
	// 3
}

func TestWithMaxExpansion(t *testing.T) {
	cases := []struct {
		name    string
		text    string
		options []svg.Option
		wantErr string
	}{
		{
			name:    "pureCallsExceeded",
			text:    `def f(int n)->int{return n;} def g(int n)->int{return f(n)+f(n);} qubit q; int i=g(0);`,
			options: []svg.Option{svg.WithMaxExpansion(2)},
			wantErr: "pure call expansion exceeds 2",
		},
		{
			name:    "pureCallsInclusive",
			text:    `def f(int n)->int{return n;} def g(int n)->int{return f(n)+f(n);} qubit q; int i=g(0);`,
			options: []svg.Option{svg.WithMaxExpansion(3)},
		},
		{
			name:    "independentCounts",
			text:    `qubit[2] q; for int i in [0:1] { reset q[i]; }`,
			options: []svg.Option{svg.WithMaxExpansion(2)},
		},
		{
			name:    "arrayBreak",
			text:    `qubit q; array[int,3] a={0,1,2}; for int i in a { reset q; break; }`,
			options: []svg.Option{svg.WithMaxExpansion(1)},
		},
		{
			name:    "arrayExceeded",
			text:    `qubit q; array[int,3] a={0,1,2}; for int i in a {} reset q;`,
			options: []svg.Option{svg.WithMaxExpansion(1)},
			wantErr: "expansion exceeds 1",
		},
		{
			name:    "nestedIterations",
			text:    `qubit q; for int i in [1:2] { for int j in [1:2] {} }`,
			options: []svg.Option{svg.WithMaxExpansion(5)},
			wantErr: "expansion exceeds 5",
		},
		{
			name:    "operationsIncludingPhase",
			text:    `qubit q; reset q; gphase(pi);`,
			options: []svg.Option{svg.WithMaxExpansion(1)},
			wantErr: "expansion exceeds 1",
		},
		{
			name:    "quantumAndClassicalWires",
			text:    `qubit q; bit[2] b;`,
			options: []svg.Option{svg.WithMaxExpansion(2)},
			wantErr: "expansion exceeds 2",
		},
		{
			name:    "sparseCastExceeded",
			text:    `qubit q; array[bit[2],3] a; a[0][0]=measure q; array[bit,3,2] b=array[bit,3,2](a);`,
			options: []svg.Option{svg.WithMaxExpansion(5)},
			wantErr: "array expansion exceeds 5",
		},
		{
			name:    "sparseCastInclusive",
			text:    `qubit q; array[bit[2],3] a; a[0][0]=measure q; array[bit,3,2] b=array[bit,3,2](a);`,
			options: []svg.Option{svg.WithMaxExpansion(6)},
		},
		{
			name:    "endAfterBox",
			text:    `def stop(qubit a){end;} qubit q; reset q; stop(q);`,
			options: []svg.Option{svg.WithMaxExpansion(1)},
			wantErr: "operation expansion exceeds 1",
		},
		{
			name:    "sparseArrayCopy",
			text:    `qubit q; array[int,3] a; a[0]=1;`,
			options: []svg.Option{svg.WithMaxExpansion(2)},
			wantErr: "expansion exceeds 2",
		},
		{
			name: "defaultInclusive",
			text: `qubit q; for int i in [1:8192] {} reset q;`,
		},
		{
			name:    "increased",
			text:    `qubit q; for int i in [1:8193] {} reset q;`,
			options: []svg.Option{svg.WithMaxExpansion(8193)},
		},
		{
			name:    "zeroUnlimited",
			text:    `qubit q; for int i in [1:8193] {} reset q;`,
			options: []svg.Option{svg.WithMaxExpansion(0)},
		},
		{
			name:    "negativeUnlimited",
			text:    `qubit q; for int i in [1:8193] {} reset q;`,
			options: []svg.Option{svg.WithMaxExpansion(-1)},
		},
		{
			name:    "defaultExceeded",
			text:    `qubit q; for int i in [1:8193] {} reset q;`,
			wantErr: "expansion exceeds 8192",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			circuit, err := compiler.Compile(c.text)
			if err != nil {
				t.Fatalf("Compile(%q): %v", c.text, err)
			}

			diagram, err := svg.SVG(circuit, svg.DefaultConfig, c.options...)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Errorf("SVG(%q) error = %v, want error containing %q", c.text, err, c.wantErr)
				}

				if diagram != "" {
					t.Errorf("SVG(%q) returned a partial diagram", c.text)
				}
				return
			}

			if err != nil {
				t.Fatalf("SVG(%q): %v", c.text, err)
			}

			if !strings.HasPrefix(diagram, "<svg") {
				t.Errorf("SVG(%q) = %q, want an SVG document", c.text, diagram)
			}
		})
	}
}
