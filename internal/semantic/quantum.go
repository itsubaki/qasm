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

// A captured segment of an alias has a stable identity even if its
// physical wires were determined by a runtime expression.
type wireSource struct {
	name   string
	origin ir.Expr
	part   int
}

// A span keeps a slice of the original register without allocating wires.
// Sets and concatenations consist of several spans in source order.
type wireSpan struct {
	source wireSource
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

func (e checker) wires(expr ir.Expr) (wireView, error) {
	switch x := expr.(type) {
	case *ir.HardwareQubit:
		return wireView{{
			source: wireSource{name: "$"},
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
		if err != nil || t.Kind == "" {
			return nil, err
		}

		if t.Kind != "qubit" {
			return nil, fmt.Errorf("expected qubit, got %s", t.Kind)
		}

		if t.qubitRegister() {
			return registerView(x.Name, t.Width), nil
		}

		return registerView(x.Name, 1), nil
	case *ir.ConcatExpr:
		var result wireView
		for _, part := range x.Values {
			view, err := e.wires(part)
			if err != nil {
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

		return e.selectView(base, x.Indices[0])
	}

	return nil, nil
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

	items := []ir.Expr{expr}
	if set, ok := expr.(*ir.SetExpr); ok {
		items = set.Values
	}

	var result wireView
	for _, item := range items {
		// Even with an unknown length, equal offsets into a single
		// captured range select the same cell. Keep negative offsets
		// relative to the end until the register length is available.
		_, isRange := item.(*ir.RangeExpr)
		if size == index.Unknown && len(base) == 1 && !isRange {
			n, known, err := e.indexInteger(item)
			if err != nil {
				return nil, err
			}

			span := wireSpan{Selection: index.Selection{Count: 1}}
			if known {
				span.source = base[0].source
				span.Start = n
			}

			result = append(result, span)
			continue
		}

		sub, err := index.Select(item, size, e.indexInteger)
		if err != nil {
			return nil, err
		}

		if sub.Count == index.Unknown {
			count := index.Unknown
			if sub.Step == 0 {
				count = 1
			}

			result = append(result, wireSpan{
				Selection: index.Selection{Count: count},
			})
			continue
		}

		result = append(result, base.selectWires(sub)...)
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

	return seen.unique("qubit")
}

func (v wireView) unique(kind string) error {
	for i, span := range v {
		if span.source.name == "" {
			continue
		}

		for _, prev := range v[:i] {
			if span.source == prev.source && span.Intersects(prev.Selection) {
				return fmt.Errorf("duplicate %s in %s", kind, span.source.name)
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
		if len(view) == 1 && view[0].Step == 0 && view[0].Count == 1 {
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
		same := a.source.name != "" && a.source == b.source
		if a.Count == index.Unknown || b.Count == index.Unknown {
			// Later lanes cannot be aligned until both lengths are known.
			return 0, same && a.Count == b.Count
		}

		n := min(a.Count-i, b.Count-j)
		if same {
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
