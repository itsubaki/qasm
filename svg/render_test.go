package svg_test

import (
	"fmt"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/svg"
)

func ExampleRender() {
	circuit, err := compiler.Compile(`
		include "stdgates.inc";
		def oracle(qubit[3] q) {}
		qubit[3] q; bit c;
		h q[0]; ctrl @ x q[0], q[1];
		barrier q; barrier q[0], q[2];
		oracle(q);
		measure q[0] -> c;
	`)
	if err != nil {
		panic(err)
	}

	layout, err := svg.NewLayout(circuit)
	if err != nil {
		panic(err)
	}

	diagram, err := svg.Render(layout, svg.DefaultConfig)
	if err != nil {
		panic(err)
	}

	fmt.Printf("%s ... %s", diagram[:4], diagram[len(diagram)-6:])

	// Output:
	// <svg ... </svg>
}
