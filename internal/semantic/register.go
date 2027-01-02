package semantic

import (
	"fmt"
	"slices"
	"sort"

	"github.com/itsubaki/qasm/internal/index"
	"github.com/itsubaki/qasm/ir"
)

// A captured segment of an alias has a stable identity even if its
// physical wires were determined by a runtime expression.
type wireSource struct {
	name   string
	origin ir.Expr
	part   int
}

type partialRange struct {
	base   wireView
	bounds index.Bounds
}

// Each span represents a register slice without allocating its wires.
type wireSpan struct {
	partial *partialRange
	source  wireSource
	index.Selection
}

type wireView []wireSpan

func registerView(name string, size int) wireView {
	return wireView{{
		source: wireSource{name: name},
		Selection: index.Selection{
			Step:  1,
			Count: size,
		},
	}}
}

func (v wireView) capture(name string, origin ir.Expr) wireView {
	// An identifier can refer directly to another alias. Never change
	// the source view when binding a new name.
	result := slices.Clone(v)
	for i := range result {
		if result[i].source.name == "" {
			result[i].source = wireSource{
				name:   name,
				origin: origin,
				part:   i,
			}
		}
	}

	return result
}

// Map a register selection to its original positions. An unknown range
// prevents positional alignment, but must not erase adjacent known spans.
func (e checker) selectView(base wireView, expr ir.Expr) (wireView, error) {
	var size int
	for _, span := range base {
		if span.Count == index.Unknown {
			size = index.Unknown
			break
		}

		size += span.Count
	}

	if r, ok := expr.(*ir.RangeExpr); ok {
		bounds, err := index.ResolveRange(r, size, e.indexInteger)
		if err != nil {
			return nil, err
		}

		if bounds.Full() {
			return base, nil
		}

		sub := bounds.RegisterSelection()
		if sub.Count != index.Unknown && size != index.Unknown {
			return base.selectWires(sub), nil
		}

		if sub.Count == 1 {
			return wireView{base.at(sub.Start).span()}, nil
		}

		// Keep the projection for later subscripts even when only the
		// selected width is known. Positions here are local to the slice.
		return wireView{{
			Selection: index.Selection{
				Step:  1,
				Count: sub.Count,
			},
			partial: &partialRange{
				base:   base,
				bounds: bounds,
			},
		}}, nil
	}

	items := []ir.Expr{expr}
	if set, ok := expr.(*ir.SetExpr); ok {
		items = set.Values
	}

	var result wireView
	for _, item := range items {
		n, known, err := e.indexInteger(item)
		if err != nil {
			return nil, err
		}

		var cell wireRef
		if known {
			cell = base.at(n)
		}

		result = append(result, cell.span())
	}

	return result, nil
}

// Split a selection only where it crosses a concatenation boundary.
func (v wireView) selectWires(sub index.Selection) wireView {
	var result wireView
	var offset int64
	for _, span := range v {
		end := offset + int64(span.Count)
		first, last := 0, sub.Count
		if len(v) > 1 {
			if sub.Step < 0 {
				first = sort.Search(sub.Count, func(i int) bool { return sub.At(i) < end })
				last = sort.Search(sub.Count, func(i int) bool { return sub.At(i) < offset })
			} else {
				first = sort.Search(sub.Count, func(i int) bool { return sub.At(i) >= offset })
				last = sort.Search(sub.Count, func(i int) bool { return sub.At(i) >= end })
			}
		}

		if first < last {
			span.Selection = span.Compose(index.Selection{
				Start: sub.At(first) - offset,
				Step:  sub.Step,
				Count: last - first,
			})
			result = append(result, span)
		}

		offset = end
	}

	if sub.Step < 0 {
		slices.Reverse(result)
	}

	return result
}

func (v wireView) unique(kind string) error {
	for i, span := range v {
		for _, prev := range v[:i] {
			if span.overlaps(prev) == overlap {
				return fmt.Errorf("duplicate %s", kind)
			}
		}
	}

	return nil
}

type match uint8

const (
	unknown match = iota
	disjoint
	overlap
)

type wireRef struct {
	source wireSource
	offset int64
}

func (cell wireRef) span() wireSpan {
	return wireSpan{
		source: cell.source,
		Selection: index.Selection{
			Start: cell.offset,
			Count: 1,
		},
	}
}

// Walk from the end specified by the sign, so an unknown middle length
// does not hide a known prefix or suffix.
func (v wireView) at(n int64) wireRef {
	for len(v) > 0 {
		var span wireSpan
		if n < 0 {
			span, v = v[len(v)-1], v[:len(v)-1]
		} else {
			span, v = v[0], v[1:]
		}

		if span.Count == index.Unknown {
			if len(v) > 0 && n != 0 && n != -1 {
				return wireRef{}
			}

			return span.at(n)
		}

		if n >= int64(span.Count) {
			n -= int64(span.Count)
		} else if n < -int64(span.Count) {
			n += int64(span.Count)
		} else {
			return span.at(n)
		}
	}

	return wireRef{}
}

func (s wireSpan) at(n int64) wireRef {
	if s.Count != index.Unknown {
		n = s.At(int(index.Normalize(n, s.Count)))
	}

	if s.partial != nil {
		if pos, ok := s.partial.bounds.At(n); ok {
			if cell := s.partial.base.at(pos); cell.source.name != "" {
				return cell
			}
		}
	}

	return wireRef{
		source: s.source,
		offset: n,
	}
}

func (s wireSpan) contains(cell wireRef) match {
	if cell.source.name == "" {
		return unknown
	}

	if s.partial != nil || s.Count == index.Unknown {
		if s.at(0) == cell || s.at(-1) == cell {
			return overlap
		}

		if s.source != cell.source {
			return unknown
		}

		if s.Count == index.Unknown {
			return overlap
		}
	}

	return s.compareFixed(cell.span())
}

func (v wireView) contains(cell wireRef) match {
	result := disjoint
	for _, span := range v {
		switch span.contains(cell) {
		case overlap:
			return overlap
		case unknown:
			result = unknown
		}
	}

	return result
}

func (s wireSpan) overlaps(other wireSpan) match {
	if s.Count == index.Unknown || other.Count == index.Unknown || s.partial != nil || other.partial != nil {
		if s.source.name != "" && s.source == other.source && s.Count == index.Unknown && other.Count == index.Unknown {
			return overlap
		}

		for _, offset := range []int64{0, -1} {
			if s.contains(other.at(offset)) == overlap || other.contains(s.at(offset)) == overlap {
				return overlap
			}
		}

		return unknown
	}

	return s.compareFixed(other)
}

func (s wireSpan) compareFixed(other wireSpan) match {
	if s.source.name != "" && s.source == other.source && s.Intersects(other.Selection) {
		return overlap
	}

	return s.separation(other)
}

// Distinct dynamic bindings can still refer to the same physical wire.
// Opposite ends of an unknown-length register can also coincide.
func (s wireSpan) separation(other wireSpan) match {
	if s.source.name == "" || other.source.name == "" {
		return unknown
	}

	if s.source != other.source && (s.source.origin != nil || other.source.origin != nil) {
		return unknown
	}

	if s.source == other.source && (s.Start < 0) != (other.Start < 0) {
		return unknown
	}

	return disjoint
}

// Each valid register slice contributes at least one wire. The executor
// rejects empty register selections before broadcasting.
func (v wireView) minimumWidth() int {
	var width int
	for _, span := range v {
		width += max(1, span.Count)
	}

	return width
}

type registerOperand struct {
	view   wireView
	scalar bool
}

func (a registerOperand) collision(b registerOperand) (int64, match) {
	if a.scalar {
		cell := a.view.at(0)
		return cell.offset, b.view.contains(cell)
	}

	if b.scalar {
		return b.collision(a)
	}

	return a.view.collision(b.view)
}

// Compare aligned arithmetic progressions without expanding a register.
func (v wireView) collision(other wireView) (int64, match) {
	// Compare both ends before advancing past a variable-length span.
	for _, offset := range []int64{0, -1} {
		cell := v.at(offset)
		if cell.source.name != "" && cell == other.at(offset) {
			return cell.offset, overlap
		}
	}

	result := disjoint
	var i, j int
	for len(v) > 0 && len(other) > 0 {
		a, b := v[0], other[0]
		same := a.source.name != "" && a.source == b.source
		if a.Count == index.Unknown || b.Count == index.Unknown {
			// Later lanes cannot be aligned until both lengths are known.
			if same && a.Count == b.Count {
				return 0, overlap
			}

			return 0, unknown
		}

		if a.separation(b) == unknown {
			result = unknown
		}

		n := min(a.Count-i, b.Count-j)
		if same {
			start, delta := a.At(i), b.At(j)-a.At(i)
			step := a.Step - b.Step
			if delta == 0 {
				return start, overlap
			}

			if step != 0 && delta%step == 0 && delta/step >= 0 && delta/step < int64(n) {
				return start + a.Step*(delta/step), overlap
			}
		}

		i, j = i+n, j+n
		if i == a.Count {
			v, i = v[1:], 0
		}

		if j == b.Count {
			other, j = other[1:], 0
		}
	}

	return 0, result
}
