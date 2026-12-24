// Package transpiler runs ordered transformations on circuit IR.
package transpiler

import (
	"fmt"

	"github.com/itsubaki/qasm/ir"
)

// Pass transforms a circuit and returns a non-nil circuit on success.
type Pass func(*ir.Circuit) (*ir.Circuit, error)

// Transpile runs passes in order, passing each result to the next pass.
// It stops on the first error. With no passes it returns circuit unchanged.
func Transpile(circuit *ir.Circuit, passes ...Pass) (*ir.Circuit, error) {
	for i, pass := range passes {
		if pass == nil {
			return nil, fmt.Errorf("transpiler: nil pass at index %d", i)
		}

		next, err := pass(circuit)
		if err != nil {
			return nil, fmt.Errorf("transpiler pass[%d]: %w", i, err)
		}
		if next == nil {
			return nil, fmt.Errorf("transpiler pass[%d] returned a nil circuit", i)
		}

		circuit = next
	}

	return circuit, nil
}
