package optimizer

import "github.com/itsubaki/qasm/ir"

func simplifyBranches(circuit *ir.Circuit) (bool, error) {
	r := &rewriter{
		operation: func(op ir.Op) (ir.Op, bool) {
			branch, ok := op.(*ir.If)
			if !ok {
				return op, false
			}

			condition, ok := truth(branch.Condition)
			if !ok {
				return op, false
			}

			body := branch.Else
			if condition {
				body = branch.Then
			}

			// Both branches execute in an enclosed scope in the executor.
			return &ir.Block{
				Body: body,
			}, true
		},
	}

	return r.circuit(circuit)
}
