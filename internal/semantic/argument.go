package semantic

import (
	"fmt"

	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

const MaxCallDepth = 256

// QubitSet tracks wires across successive operands of a single operation.
type QubitSet[T ~int] map[T]bool

// Add stops at the first duplicate, including repeats within one operand.
func (seen QubitSet[T]) Add(ids []T) (T, bool) {
	for _, id := range ids {
		if seen[id] {
			return id, false
		}

		seen[id] = true
	}

	return 0, true
}

// UniqueQubits rejects repeated wires within one operand list or alias.
func UniqueQubits[T ~int](qubits []T) error {
	seen := make(QubitSet[T], len(qubits))
	if id, ok := seen.Add(qubits); !ok {
		return fmt.Errorf("duplicate qubit %d", id)
	}

	return nil
}

// CheckArrayAccess validates the reference before evaluating its indices.
func CheckArrayAccess(expr ir.Expr, param ir.Parameter, readOnly func(string) bool) error {
	base, err := ArrayBase(expr, param.Type.ReadOnly)
	if err != nil {
		return fmt.Errorf("array parameter %q %w", param.Name, err)
	}

	if !param.Type.ReadOnly && readOnly(base.Name) {
		return fmt.Errorf("cannot pass a readonly array to mutable parameter %q", param.Name)
	}

	return nil
}

// ArrayBase follows slices and subscripts to their backing variable.
// An array cast creates temporary storage suitable only for readonly arguments.
func ArrayBase(expr ir.Expr, readonly bool) (*ir.Identifier, error) {
	for {
		switch x := expr.(type) {
		case *ir.IndexExpr:
			expr = x.Value
		case *ir.Identifier:
			return x, nil
		case *ir.CastExpr:
			if readonly && x.Type.Kind == "array" {
				return nil, nil
			}

			return nil, fmt.Errorf("requires an array reference")
		default:
			return nil, fmt.Errorf("requires an array reference")
		}
	}
}

// CheckShape checks an array argument against a rank or explicit dimensions.
// Dimensions unknown until execution are checked by the executor.
func CheckShape(typ ir.Type, shape []int, sizeOf func(ir.Expr) (int, error)) error {
	if typ.Rank != nil {
		rank, err := sizeOf(typ.Rank)
		if err != nil {
			return err
		}

		if rank != value.Unsized && rank != len(shape) {
			return fmt.Errorf("array rank mismatch: got=%d, want=%d", len(shape), rank)
		}
	} else {
		if len(typ.Dimensions) != len(shape) {
			return fmt.Errorf("array rank mismatch: got=%d, want=%d", len(shape), len(typ.Dimensions))
		}

		for i, dim := range typ.Dimensions {
			size, err := sizeOf(dim)
			if err != nil {
				return err
			}

			if size >= 0 && shape[i] >= 0 && size != shape[i] {
				return fmt.Errorf("array dimension mismatch at axis %d: got=%d, want=%d", i, shape[i], size)
			}
		}
	}

	return nil
}

// Broadcast tracks the common length of register operands. A call with only
// scalar operands runs once, even when there are no target operands.
type Broadcast struct {
	size int
	set  bool
}

func (b *Broadcast) Add(size int) bool {
	if b.set && size != b.size {
		return false
	}

	b.size, b.set = size, true
	return true
}

func (b Broadcast) Size() int {
	if !b.set {
		return 1
	}

	return b.size
}
