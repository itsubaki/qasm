package semantic

import (
	"fmt"
	"slices"
	"sort"

	"github.com/itsubaki/qasm/internal/index"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

func (t inferredType) qubitRegister() bool {
	return t.Kind == "qubit" && (t.Width != value.Unsized || t.DynamicWidth)
}

func (e checker) checkMeasurement(dst inferredType, m *ir.MeasureExpr) error {
	src, err := e.expressionType(m.Operand)
	if err != nil {
		return err
	}

	target := dst.operandType()
	if dst.wordBit {
		target = scalarBit()
	}

	if target.Kind != "bit" {
		return fmt.Errorf("measurement requires a bit destination")
	}

	if src.Kind == "" {
		return nil
	}

	if target.BitVector() != src.qubitRegister() {
		return fmt.Errorf("measurement size mismatch: expected scalar bit for a scalar qubit and bit register for a qubit register")
	}

	if differentSizes(target.Width, src.Width) {
		return fmt.Errorf("measurement size mismatch: got=%d, want=%d", src.Width, target.Width)
	}

	return nil
}

func (e checker) checkQubitArgument(param ir.Parameter, arg ir.Expr) error {
	src, err := e.expressionType(arg)
	if err != nil || src.Kind == "" {
		return err
	}

	if src.Kind != "qubit" {
		return fmt.Errorf("expected qubit, got %s", src.Kind)
	}

	dst := e.declared(param.Type)
	if !dst.qubitRegister() && src.qubitRegister() {
		return fmt.Errorf("expected scalar qubit for %q", param.Name)
	}

	if dst.qubitRegister() && (!src.qubitRegister() || differentSizes(dst.Width, src.Width)) {
		return fmt.Errorf("qubit array size mismatch for %q", param.Name)
	}

	return nil
}

// A span keeps a slice of the original register without allocating wires.
// Sets and concatenations consist of several spans in source order.
type wireSpan struct {
	source string
	index.Selection
}

type wireView []wireSpan

func (e checker) wires(expr ir.Expr) (wireView, error) {
	switch x := expr.(type) {
	case *ir.HardwareQubit:
		return wireView{{
			source: "$",
			Selection: index.Selection{
				Start: x.Index,
				Count: 1,
			},
		}}, nil
	case *ir.Identifier:
		if view, ok := e.aliases[x.Name]; ok {
			return view, nil
		}

		t, err := e.expressionType(x)
		if err != nil || t.Kind == "" || t.DynamicWidth {
			return nil, err
		}

		if t.Kind != "qubit" {
			return nil, fmt.Errorf("expected qubit, got %s", t.Kind)
		}

		return wireView{{
			source: x.Name,
			Selection: index.Selection{
				Step:  1,
				Count: max(1, t.Width),
			},
		}}, nil
	case *ir.ConcatExpr:
		var result wireView
		for _, part := range x.Values {
			view, err := e.wires(part)
			if err != nil || view == nil {
				return nil, err
			}

			result = append(result, view...)
		}

		return result, nil
	case *ir.IndexExpr:
		base, err := e.wires(x.Value)
		if err != nil || base == nil || len(x.Indices) != 1 {
			return nil, err
		}

		var size int
		for _, span := range base {
			size += span.Count
		}

		items := x.Indices
		if set, ok := items[0].(*ir.SetExpr); ok {
			items = set.Values
		}

		var result wireView
		for _, item := range items {
			sub, err := index.Select(item, size, e.indexInteger)
			if err != nil {
				return nil, err
			}

			if sub.Count == index.Unknown {
				if sub.Step != 0 {
					return nil, nil
				}

				// An unknown scalar occupies one lane. Other lanes can
				// still establish a collision independently of its value.
				result = append(result, wireSpan{
					Selection: index.Selection{Count: 1},
				})
				continue
			}

			result = append(result, base.selectWires(sub)...)
		}

		return result, nil
	}

	return nil, nil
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

// Functions, aliases and measurements require all wires to be distinct.
func (e checker) uniqueWires(args ...ir.Expr) error {
	var seen wireView
	for _, arg := range args {
		view, err := e.wires(arg)
		if err != nil {
			return err
		}

		seen = append(seen, view...)
	}

	return seen.unique()
}

func (v wireView) unique() error {
	for i, span := range v {
		if span.source == "" {
			continue
		}

		for _, prev := range v[:i] {
			if span.source == prev.source && span.Intersects(prev.Selection) {
				return fmt.Errorf("duplicate qubit in %s", span.source)
			}
		}
	}

	return nil
}

// Gates pair operands by position. Only a collision within the same
// broadcast lane is invalid. Scalars repeat in every lane.
func (e checker) checkGateWires(args []ir.Expr) error {
	var broadcast Broadcast
	var views []wireView
	for _, arg := range args {
		t, err := e.expressionType(arg)
		if err != nil {
			return err
		}

		if t.qubitRegister() && !t.DynamicWidth && !broadcast.Add(t.Width) {
			return fmt.Errorf("gate broadcast size mismatch")
		}

		view, err := e.wires(arg)
		if err != nil {
			return err
		}

		if len(view) == 1 && !t.qubitRegister() {
			view = slices.Clone(view)
			view[0].Step = 0
			view[0].Count = 1
		}

		views = append(views, view)
	}

	for i, view := range views {
		if len(view) == 1 && view[0].Step == 0 {
			view[0].Count = broadcast.Size()
		}

		for _, prev := range views[:i] {
			if id, ok := view.collision(prev); ok {
				return fmt.Errorf("duplicate gate operand %d", id)
			}
		}
	}

	return nil
}

// Compare aligned arithmetic progressions without expanding a register.
func (v wireView) collision(other wireView) (int64, bool) {
	var i, j int
	for len(v) > 0 && len(other) > 0 {
		a, b := v[0], other[0]
		n := min(a.Count-i, b.Count-j)

		if a.source != "" && a.source == b.source {
			start, delta := a.At(i), b.At(j)-a.At(i)
			step := a.Step - b.Step
			if delta == 0 {
				return start, true
			}

			if step != 0 && delta%step == 0 && delta/step >= 0 && delta/step < int64(n) {
				return start + a.Step*(delta/step), true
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

	return 0, false
}
