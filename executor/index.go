package executor

import (
	"fmt"

	"github.com/itsubaki/q"
	"github.com/itsubaki/qasm/internal/index"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

type indexKind int

const (
	registerIndex indexKind = iota
	wordIndex
)

func (e *executor) indices(expr ir.Expr, length int, kind indexKind) ([]int, bool, error) {
	switch expr := expr.(type) {
	case *ir.RangeExpr:
		span, err := index.Range(expr, length, e.indexInteger)
		if err != nil {
			return nil, false, err
		}

		indices := make([]int, span.Count)
		for i := range indices {
			indices[i] = int(span.At(i))
		}

		return indices, true, nil
	case *ir.SetExpr:
		values, err := e.values(expr.Values)
		if err != nil {
			return nil, false, err
		}

		var indices []int
		for _, value := range values {
			n, err := integer(value)
			if err != nil {
				return nil, false, err
			}

			if kind == wordIndex {
				n = index.Normalize(n, length)
			}

			if n < 0 || n >= int64(length) {
				return nil, false, fmt.Errorf("index %d out of range [0:%d]", n, length)
			}

			indices = append(indices, int(n))
		}

		return indices, true, nil
	default:
		val, err := e.expr(expr)
		if err != nil {
			return nil, false, err
		}

		n, err := integer(val)
		if err != nil {
			return nil, false, err
		}

		if kind != registerIndex {
			n = index.Normalize(n, length)
		}

		if n < 0 || n >= int64(length) {
			return nil, false, fmt.Errorf("index %d out of range [0:%d]", n, length)
		}

		return []int{int(n)}, false, nil
	}
}

func (e *executor) indexInteger(expr ir.Expr) (int64, bool, error) {
	v, err := e.expr(expr)
	if err != nil {
		return 0, false, err
	}

	n, err := integer(v)
	return n, true, err
}

func (e *executor) indexArray(a *array, exprs []ir.Expr) (*binding, error) {
	if len(exprs) > len(a.typ.Dimensions) {
		return nil, fmt.Errorf("too many array indices: got=%d, rank=%d", len(exprs), len(a.typ.Dimensions))
	}

	selections := make([]index.Selection, len(exprs))
	for i, expr := range exprs {
		size, err := e.size(a.typ.Dimensions[i])
		if err != nil {
			return nil, err
		}

		selection, err := index.Select(expr, size, e.indexInteger)
		if err != nil {
			return nil, err
		}

		selections[i] = selection
	}

	return a.selectIndices(selections), nil
}

func (e *executor) index(val any, kind indexKind, exprs ...ir.Expr) (*binding, error) {
	if len(exprs) == 0 {
		return nil, fmt.Errorf("index expression has no indices")
	}

	if a, ok := val.(*array); ok {
		return e.indexArray(a, exprs)
	}

	if len(exprs) > 1 {
		return nil, fmt.Errorf("expected one register index, got %d", len(exprs))
	}

	var length int
	switch val := val.(type) {
	case register:
		if val.qubits == nil && !val.array {
			return nil, fmt.Errorf("cannot index scalar bit")
		}

		length = len(val.clbits)
		if val.qubits != nil {
			if !val.array {
				return nil, fmt.Errorf("cannot index scalar qubit")
			}

			length = len(val.qubits)
		}
	case []any:
		length = len(val)
	case []bool:
		length = len(val)
	default:
		return nil, fmt.Errorf("cannot index %T", val)
	}

	indices, multiple, err := e.indices(exprs[0], length, kind)
	if err != nil {
		return nil, err
	}

	if len(indices) == 0 {
		return nil, fmt.Errorf("cannot index register with an empty index set")
	}

	switch val := val.(type) {
	case register:
		var qubits []q.Qubit
		var clbits []*bool
		kind := "bit"

		if val.qubits != nil {
			kind, qubits = "qubit", []q.Qubit{}
			for _, i := range indices {
				qubits = append(qubits, val.qubits[i])
			}
		} else {
			clbits = []*bool{}
			for _, i := range indices {
				clbits = append(clbits, val.clbits[i])
			}
		}

		return &binding{
			value: register{
				array:  multiple,
				qubits: qubits,
				clbits: clbits,
			},
			typ: ir.Type{
				Kind: kind,
			},
		}, nil
	case []any:
		if !multiple {
			return &binding{
				value: val[indices[0]],
			}, nil
		}

		out := make([]any, len(indices))
		for i, index := range indices {
			out[i] = val[index]
		}

		return &binding{
			value: out,
		}, nil
	case []bool:
		if !multiple {
			return &binding{
				value: value.Bit(val[indices[0]]),
			}, nil
		}

		out := make([]bool, len(indices))
		for i, index := range indices {
			out[i] = val[index]
		}

		return &binding{
			value: out,
		}, nil
	}

	return nil, fmt.Errorf("cannot index %T", val)
}
