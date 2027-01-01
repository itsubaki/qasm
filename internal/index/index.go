// Package index resolves inclusive OpenQASM slices without materializing their cells.
package index

import (
	"fmt"

	"github.com/itsubaki/qasm/ir"
)

const Unknown = -1

// Evaluate reports an integer or a value known only at execution time.
type Evaluate func(ir.Expr) (int64, bool, error)

// Selection uses Step zero for a scalar and Count Unknown for runtime bounds.
type Selection struct {
	Start, Step int64
	Count       int
	domain      *Selection // Possible positions of a scalar selected from a fixed slice.
}

func (s Selection) At(i int) int64 {
	return s.Start + int64(i)*s.Step
}

// Compose maps a subscript on this slice back to the original axis.
func (s Selection) Compose(sub Selection) Selection {
	if s.Count == Unknown {
		sub.Count = Unknown
		sub.domain = nil
	} else if sub.Count == Unknown && sub.Step == 0 {
		domain := s
		if sub.domain != nil {
			domain = s.Compose(*sub.domain)
		}

		sub.domain = &domain
	}

	sub.Start = s.At(int(sub.Start))
	sub.Step *= s.Step
	return sub
}

// Candidates bounds a runtime scalar by its enclosing slice.
func (s Selection) Candidates(size int) Selection {
	if s.domain != nil {
		return *s.domain
	}

	if s.Count == Unknown {
		return Selection{
			Step:  1,
			Count: size,
		}
	}

	return s
}

// Normalize counts negative offsets from the end of the current selection.
func Normalize(n int64, size int) int64 {
	if n < 0 {
		return n + int64(size)
	}

	return n
}

// Register resolves one index in a register or word, including set members.
func Register(n int64, size int) (int64, error) {
	i := Normalize(n, size)
	if i < 0 || i >= int64(size) {
		return 0, fmt.Errorf("register index %d out of range for size %d", n, size)
	}

	return i, nil
}

func Select(expr ir.Expr, size int, eval Evaluate) (Selection, error) {
	switch expr := expr.(type) {
	case *ir.SetExpr:
		return Selection{}, fmt.Errorf("arrays do not support set indexing")
	case *ir.RangeExpr:
		return Range(expr, size, eval)
	}

	n, known, err := eval(expr)
	if err != nil {
		return Selection{}, err
	}

	if size == 0 {
		return Selection{}, fmt.Errorf("array index out of range for size 0")
	}

	if !known || size < 0 {
		return Selection{
			Count: Unknown,
		}, nil
	}

	n = Normalize(n, size)
	if n < 0 || n >= int64(size) {
		return Selection{}, fmt.Errorf("array index %d out of range for size %d", n, size)
	}

	return Selection{
		Start: n,
		Count: 1,
	}, nil
}

// Array and register ranges use inclusive bounds and count negative
// endpoints from the end. Keep the range compact until values are needed.
func Range(expr *ir.RangeExpr, size int, eval Evaluate) (Selection, error) {
	start, step, stop := int64(0), int64(1), int64(size-1)
	bounds := []*int64{&start, &step, &stop}
	known := size >= 0
	for i, bound := range []ir.Expr{
		expr.Start,
		expr.Step,
		expr.Stop,
	} {
		if bound == nil {
			continue
		}

		n, static, err := eval(bound)
		if err != nil {
			return Selection{}, err
		}

		if !static {
			known = false
			continue
		}

		if i != 1 && size >= 0 {
			n = Normalize(n, size)
			if n < 0 || n >= int64(size) {
				return Selection{}, fmt.Errorf("range endpoint %d out of range for size %d", n, size)
			}
		}

		*bounds[i] = n
	}

	if step == 0 {
		return Selection{}, fmt.Errorf("range step must not be zero")
	}

	if !known {
		return Selection{
			Step:  1,
			Count: Unknown,
		}, nil
	}

	if step < 0 {
		if expr.Start == nil {
			start = int64(size - 1)
		}

		if expr.Stop == nil {
			stop = 0
		}
	}

	sel := Selection{
		Start: start,
		Step:  step,
	}

	if step > 0 && start <= stop || step < 0 && start >= stop {
		sel.Count = int((stop-start)/step) + 1
	}

	return sel, nil
}

// An unknown bound cannot prove that two mutable references are disjoint.
func (a Selection) Intersects(b Selection) bool {
	a = a.Candidates(Unknown)
	b = b.Candidates(Unknown)

	if a.Count == 0 || b.Count == 0 {
		return false
	}

	if a.Count < 0 || b.Count < 0 {
		return true
	}

	if a.Count > b.Count {
		a, b = b, a
	}

	for i := range a.Count {
		d := a.Start + int64(i)*a.Step - b.Start
		if d == 0 || b.Step != 0 && d%b.Step == 0 && d/b.Step >= 0 && d/b.Step < int64(b.Count) {
			return true
		}
	}

	return false
}
