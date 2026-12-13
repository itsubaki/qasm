// Package optimizer provides static, semantics-preserving circuit IR optimization.
package optimizer

import (
	"fmt"

	"github.com/itsubaki/qasm/ir"
)

// OptimizeFunc updates a circuit and reports whether it changed. Functions must
// preserve circuit semantics and make progress toward a fixed point.
type OptimizeFunc func(circuit *ir.Circuit) (bool, error)

var passes = []OptimizeFunc{
	propagateConstants,
	foldConstants,
	simplifyBranches,
	simplifyModifiers,
	removeIdentities,
	cancelInverses,
	cancelStaticCalls,
	mergeRotations,
	mergeStaticRotations,
}

// Optimize validates and copies circuit, then applies optimization passes until
// none changes it. The input is never modified. Expressions requiring runtime
// evaluation and gates whose semantics are unknown are preserved.
func Optimize(circuit *ir.Circuit) (*ir.Circuit, error) {
	if err := ir.Validate(circuit); err != nil {
		return nil, fmt.Errorf("optimizer input: %w", err)
	}

	out, err := ir.Clone(circuit)
	if err != nil {
		return nil, err
	}

	for {
		changed, err := optimize(out, passes)
		if err != nil {
			return nil, err
		}

		if !changed {
			break
		}
	}

	if err := ir.Validate(out); err != nil {
		return nil, fmt.Errorf("optimizer output: %w", err)
	}

	return out, nil
}

func optimize(circuit *ir.Circuit, funcs []OptimizeFunc) (bool, error) {
	var changed bool
	for i, optimize := range funcs {
		updated, err := optimize(circuit)
		if err != nil {
			return false, fmt.Errorf("optimizer pass[%d]: %w", i, err)
		}

		changed = changed || updated
	}

	return changed, nil
}
