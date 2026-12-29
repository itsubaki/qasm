package executor

import (
	"fmt"

	"github.com/itsubaki/q"
	"github.com/itsubaki/qasm/angle"
	"github.com/itsubaki/qasm/internal/index"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

type register struct {
	qubits []q.Qubit
	clbits []*bool
	array  bool
}

type array struct {
	items []*binding
	typ   ir.Type
}

// selectIndices builds a view, retaining each sliced axis and sharing cells
// with the original array so assignments and mutable arguments update it.
func (a *array) selectIndices(selections []index.Selection) *binding {
	first := selections[0]
	if first.Step == 0 {
		item := a.items[first.Start]
		if len(selections) == 1 {
			return item
		}

		return item.value.(*array).selectIndices(selections[1:])
	}

	items := make([]*binding, first.Count)
	for i := range first.Count {
		index := first.At(i)
		item := a.items[index]
		if len(selections) > 1 {
			item = item.value.(*array).selectIndices(selections[1:])
		}

		items[i] = item
	}

	var dimensions []ir.Expr
	for _, selection := range selections {
		if selection.Step != 0 {
			dimensions = append(dimensions, &ir.Literal{
				Value: int64(selection.Count),
			})
		}
	}

	typ := ir.Type{
		Kind:       a.typ.Kind,
		Size:       a.typ.Size,
		Element:    a.typ.Element,
		Dimensions: append(dimensions, a.typ.Dimensions[len(selections):]...),
		Rank:       a.typ.Rank,
		ReadOnly:   a.typ.ReadOnly,
	}

	return &binding{
		typ: typ,
		value: &array{
			items: items,
			typ:   typ,
		},
	}
}

func (r register) bits() []bool {
	bits := make([]bool, len(r.clbits))
	for i, cell := range r.clbits {
		bits[i] = *cell
	}

	return bits
}

func isBitArray(typ ir.Type) bool {
	return typ.Kind == "array" && len(typ.Dimensions) == 1 &&
		typ.Element != nil && typ.Element.Kind == "bit" && typ.Element.Size == nil
}

// The two views share cells so a mutable parameter can update a register
// or a slice of it. Ordinary value conversions copy the bits instead.
func (a *array) bitRegister() register {
	cells := make([]*bool, len(a.items))
	for i, item := range a.items {
		cells[i] = item.value.(register).clbits[0]
	}

	return register{
		clbits: cells,
		array:  true,
	}
}

func (r register) bitType() ir.Type {
	typ := ir.Type{
		Kind: "bit",
	}

	if r.array {
		typ.Size = &ir.Literal{
			Value: int64(len(r.clbits)),
		}
	}

	return typ
}

func (r register) bitArray() *array {
	element := ir.Type{
		Kind:       "bit",
		Dimensions: []ir.Expr{},
	}

	items := make([]*binding, len(r.clbits))
	for i := range r.clbits {
		items[i] = &binding{
			typ: element,
			value: register{
				clbits: r.clbits[i : i+1],
			},
		}
	}

	return &array{
		items: items,
		typ: ir.Type{
			Kind:    "array",
			Element: &element,
			Dimensions: []ir.Expr{&ir.Literal{
				Value: int64(len(items)),
			}},
		},
	}
}

func (e *executor) quantum(expr ir.Expr) (register, error) {
	value, err := e.expr(expr)
	if err != nil {
		return register{}, err
	}

	reg, ok := value.(register)
	if !ok || reg.qubits == nil {
		return register{}, fmt.Errorf("expected a quantum operand, got %T", value)
	}

	return reg, nil
}

func uniqueQubits(qubits []q.Qubit) error {
	seen := make(map[q.Qubit]bool, len(qubits))
	for _, id := range qubits {
		if seen[id] {
			return fmt.Errorf("duplicate qubit %d", id)
		}

		seen[id] = true
	}

	return nil
}

func (e *executor) measure(qubits []q.Qubit) []bool {
	bits := make([]bool, len(qubits))
	if len(qubits) == 0 {
		return bits
	}

	qsim := e.state.result.Q
	for i, qb := range qubits {
		bits[i] = qsim.Measure(qb).IsOne()
	}

	return bits
}

func (e *executor) readOnly(expr ir.Expr) bool {
	switch expr := expr.(type) {
	case *ir.Identifier:
		sym, ok := e.env.get(expr.Name)
		return ok && (sym.constant || sym.typ.ReadOnly)
	case *ir.IndexExpr:
		return e.readOnly(expr.Value)
	default:
		return false
	}
}

func read(v any) any {
	if a, ok := v.(*array); ok && isBitArray(a.typ) {
		return a.bitRegister().bits()
	}

	if reg, ok := v.(register); ok && reg.qubits == nil {
		if !reg.array {
			return value.Bit(*reg.clbits[0])
		}

		return reg.bits()
	}

	return v
}

func snapshot(v any) any {
	if phase, ok := v.(*angle.Angle); ok {
		return phase.Radian()
	}

	if value, ok := v.(*array); ok {
		items := make([]any, len(value.items))
		for i, item := range value.items {
			items[i] = snapshot(item.value)
		}

		return items
	}

	return value.Unwrap(read(v))
}

func number(val any) (float64, error) {
	switch read(val).(type) {
	case value.Bit, []bool:
		return 0, fmt.Errorf("bit register is not a numeric argument")
	}

	return value.Number(read(val))
}

func integer(val any) (int64, error) {
	return value.Integer(read(val))
}

func boolean(val any) (bool, error) {
	return value.Boolean(read(val))
}

func classical(val any, multiple bool) register {
	bits, ok := val.([]bool)
	if !ok {
		bits = []bool{value.Unwrap(val).(bool)}
	}

	clbits := make([]*bool, len(bits))
	for i, bit := range bits {
		cell := new(bool)
		*cell = bit
		clbits[i] = cell
	}

	return register{
		clbits: clbits,
		array:  multiple,
	}
}
