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

// Bounds retains the known parts of an inclusive range. The stop bound
// need not be a selected position when the stride skips over it.
type Bounds struct {
	start, step, stop          int64
	hasStart, hasStep, hasStop bool
	size                       int
}

// ResolveRange evaluates each explicit bound once, in source order.
func ResolveRange(expr *ir.RangeExpr, size int, eval Evaluate) (Bounds, error) {
	b := Bounds{
		step:    1,
		hasStep: true,
		size:    size,
	}

	endpoint := func(expr ir.Expr) (int64, bool, error) {
		if expr == nil {
			return 0, false, nil
		}

		n, known, err := eval(expr)
		if err != nil || !known {
			return 0, false, err
		}

		if b.size < 0 {
			return n, true, nil
		}

		n = Normalize(n, size)
		if n < 0 || n >= int64(size) {
			return 0, false, fmt.Errorf("range endpoint %d out of range for size %d", n, size)
		}

		return n, true, nil
	}

	var err error
	b.start, b.hasStart, err = endpoint(expr.Start)
	if err != nil {
		return Bounds{}, err
	}

	if expr.Step != nil {
		b.step, b.hasStep, err = eval(expr.Step)
		if err != nil {
			return Bounds{}, err
		}
	}

	b.stop, b.hasStop, err = endpoint(expr.Stop)
	if err != nil {
		return Bounds{}, err
	}

	if !b.hasStep {
		return b, nil
	}

	if b.step == 0 {
		return Bounds{}, fmt.Errorf("range step must not be zero")
	}

	if expr.Start == nil {
		b.hasStart = true
		if b.step < 0 {
			b.start = int64(max(0, size) - 1)
		}
	}

	if expr.Stop == nil {
		b.hasStop = true
		if b.step > 0 {
			b.stop = int64(max(0, size) - 1)
		}
	}

	return b, nil
}

// Selection returns a compact slice when its size is known.
func (b Bounds) Selection() Selection {
	if b.size < 0 {
		return Selection{
			Step:  1,
			Count: Unknown,
		}
	}

	return b.RegisterSelection()
}

// RegisterSelection preserves offsets relative to the end of a register.
// Two bounds relative to the same end determine a count even when the
// register length is only available at execution time.
func (b Bounds) RegisterSelection() Selection {
	if !b.hasStart || !b.hasStep || !b.hasStop || b.size < 0 && (b.start < 0) != (b.stop < 0) {
		return Selection{
			Step:  1,
			Count: Unknown,
		}
	}

	sel := Selection{
		Start: b.start,
		Step:  b.step,
	}

	if b.step > 0 && b.start <= b.stop || b.step < 0 && b.start >= b.stop {
		sel.Count = int((b.stop-b.start)/b.step) + 1
	}

	return sel
}

// Full reports whether the range preserves all positions in order.
func (b Bounds) Full() bool {
	return b.hasStart && b.start == 0 && b.hasStep && b.step == 1 && b.hasStop && b.stop == int64(max(0, b.size)-1)
}

// At resolves an offset assuming it exists. Negative offsets count from
// the last selected position, which coincides with a known stop for unit strides.
func (b Bounds) At(i int64) (int64, bool) {
	if sel := b.RegisterSelection(); sel.Count != Unknown {
		n, err := Register(i, sel.Count)
		if err != nil {
			return 0, false
		}

		return sel.At(int(n)), true
	}

	if i >= 0 && b.hasStart && (i == 0 || b.hasStep) {
		return b.start + i*b.step, true
	}

	if i < 0 && b.hasStop && b.hasStep && (b.step == 1 || b.step == -1) {
		return b.stop + (i+1)*b.step, true
	}

	return 0, false
}

func Range(expr *ir.RangeExpr, size int, eval Evaluate) (Selection, error) {
	b, err := ResolveRange(expr, size, eval)
	if err != nil {
		return Selection{}, err
	}

	return b.Selection(), nil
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
