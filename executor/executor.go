// Package executor interprets circuit IR without depending on an OpenQASM parser.
package executor

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/itsubaki/q"
	"github.com/itsubaki/q/math/matrix"
	"github.com/itsubaki/q/math/vector"
	"github.com/itsubaki/qasm/angle"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/value"
)

var (
	ErrTooManyQubits = errors.New("too many qubits")
	ErrStepLimit     = errors.New("execution step limit exceeded")
)

var (
	errEnd      = errors.New("end")
	errBreak    = errors.New("break")
	errContinue = errors.New("continue")
)

type returned struct {
	value any
}

func (*returned) Error() string {
	return "return"
}

// Result contains the final simulator state and snapshots of global bindings.
// Registers are represented as slices, including scalar registers of length one.
// HardwareQubits maps physical labels to their simulator slots. Resolved wire
// labels are grouped in wire order, since IR labels need not be unique.
type Result struct {
	Q              *q.Q
	Qubits         map[string][]q.Qubit
	Clbits         map[string][]bool
	Variables      map[string]any
	HardwareQubits map[int64]q.Qubit
	// QubitOrder lists global quantum declarations in allocation order, excluding aliases.
	QubitOrder []string
	// QubitArrays lists global quantum array names, including aliases.
	QubitArrays []string
	// Names lists global symbols, including definitions and built-in constants.
	Names []string
}

type binding struct {
	value    any
	typ      ir.Type
	constant bool
}

type definition struct {
	gate     *ir.GateDefinition
	function *ir.FunctionDefinition
	env      *scope
}

type register struct {
	qubits []q.Qubit
	clbits []*bool
	array  bool
}

type arraySelection struct {
	indices  []int
	multiple bool
}

type array struct {
	items []*binding
	typ   ir.Type
}

// selectIndices builds a view, retaining each sliced axis and sharing cells
// with the original array so assignments and mutable arguments update it.
func (a *array) selectIndices(selections []arraySelection) *binding {
	first := selections[0]
	if !first.multiple {
		item := a.items[first.indices[0]]
		if len(selections) == 1 {
			return item
		}

		return item.value.(*array).selectIndices(selections[1:])
	}

	items := make([]*binding, len(first.indices))
	for i, index := range first.indices {
		item := a.items[index]
		if len(selections) > 1 {
			item = item.value.(*array).selectIndices(selections[1:])
		}

		items[i] = item
	}

	var dimensions []ir.Expr
	for _, selection := range selections {
		if selection.multiple {
			dimensions = append(dimensions, &ir.Literal{
				Value: int64(len(selection.indices)),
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

type state struct {
	result                   *Result
	clbits                   []*bool
	resolvedClbits           map[string][]*bool
	inputs                   map[string]any
	maxQubits                int
	maxFractionalPowerQubits int
	maxSteps                 uint64
	steps                    uint64
	rand                     func() float64
}

type scope struct {
	outer   *scope
	symbols map[string]*binding
}

func (s *scope) get(name string) (*binding, bool) {
	if sym, ok := s.symbols[name]; ok {
		return sym, true
	}

	if s.outer != nil {
		return s.outer.get(name)
	}

	return nil, false
}

func (s *scope) declare(name string, sym *binding) error {
	if _, ok := s.symbols[name]; ok {
		return fmt.Errorf("%q redeclared", name)
	}

	s.symbols[name] = sym
	return nil
}

func newScope(outer *scope) *scope {
	return &scope{
		outer:   outer,
		symbols: make(map[string]*binding),
	}
}

type executor struct {
	state   *state
	env     *scope
	collect *[]*unitary
	calls   int
}

// Execute evaluates a structured or resolved circuit on a fresh state-vector
// simulator without modifying circuit. Each call starts with zeroed registers.
// Complex values, timing types, and explicit gate durations are unsupported.
// Fractional powers use principal eigenphases and default to at most 10 local
// qubits, configurable with WithMaxFractionalPowerQubits;
// inverse and integer powers execute the original instructions directly.
func Execute(circuit *ir.Circuit, options ...Option) (*Result, error) {
	if err := ir.Validate(circuit); err != nil {
		return nil, err
	}

	e := newExecutor(options...)
	if err := e.resolvedWires(circuit); err != nil {
		return nil, err
	}

	if err := e.run(circuit.Ops); err != nil && !errors.Is(err, errEnd) {
		return nil, err
	}

	return e.result(), nil
}

func newExecutor(options ...Option) *executor {
	result := &Result{
		Q:              q.New(),
		Qubits:         make(map[string][]q.Qubit),
		Clbits:         make(map[string][]bool),
		Variables:      make(map[string]any),
		HardwareQubits: make(map[int64]q.Qubit),
	}

	result.Q.Qubit().Set(vector.New(1))
	e := &executor{
		env: newScope(nil),
		state: &state{
			result:                   result,
			resolvedClbits:           make(map[string][]*bool),
			maxFractionalPowerQubits: 10,
		},
	}

	for _, option := range options {
		option(e)
	}

	if e.state.rand != nil {
		result.Q.SetRand(e.state.rand)
	}

	for name, value := range map[string]float64{
		"pi":    math.Pi,
		"π":     math.Pi,
		"tau":   2 * math.Pi,
		"τ":     2 * math.Pi,
		"euler": math.E,
		"ℇ":     math.E,
	} {
		e.env.symbols[name] = &binding{
			value:    value,
			constant: true,
		}
	}

	return e
}

func (e *executor) result() *Result {
	result := e.state.result
	result.Names = slices.Sorted(maps.Keys(e.env.symbols))
	result.QubitArrays = nil

	for name, cells := range e.state.resolvedClbits {
		result.Clbits[name] = (register{
			clbits: cells,
		}).bits()
	}

	for _, name := range result.Names {
		sym := e.env.symbols[name]
		switch value := sym.value.(type) {
		case register:
			if value.qubits != nil {
				result.Qubits[name] = slices.Clone(value.qubits)
				if value.array {
					result.QubitArrays = append(result.QubitArrays, name)
				}
			} else {
				result.Clbits[name] = value.bits()
			}
		case *definition:
		default:
			if sym.typ.Kind != "" {
				result.Variables[name] = snapshot(value)
			}
		}
	}

	return result
}

func (e *executor) enclosed() *executor {
	child := *e
	child.env = newScope(e.env)
	return &child
}

func (e *executor) tick() error {
	if e.state.maxSteps > 0 && e.state.steps >= e.state.maxSteps {
		return ErrStepLimit
	}

	e.state.steps++
	return nil
}

func (e *executor) allocate(size int) ([]q.Qubit, error) {
	if e.collect != nil {
		return nil, fmt.Errorf("cannot allocate qubits in a gate")
	}

	qsim := e.state.result.Q
	if size < 0 || size > math.MaxInt-qsim.NumQubits() {
		return nil, fmt.Errorf("invalid qubit allocation %d", size)
	}

	need := qsim.NumQubits() + size
	if e.state.maxQubits > 0 && need > e.state.maxQubits {
		return nil, fmt.Errorf("need=%d, max=%d: %w", need, e.state.maxQubits, ErrTooManyQubits)
	}

	if need >= 63 {
		return nil, fmt.Errorf("qubit allocation exceeds simulator indexing capacity")
	}

	if size == 0 {
		return []q.Qubit{}, nil
	}

	phase := complex(1, 0)
	if qsim.NumQubits() == 0 {
		phase = qsim.Amplitude()[0]
	}

	qubits := qsim.Zeros(size)
	if phase != 1 {
		for i := range qsim.Amplitude() {
			qsim.Amplitude()[i] *= phase
		}
	}

	return qubits, nil
}

func (e *executor) resolvedWires(circuit *ir.Circuit) error {
	qubits, err := e.allocate(len(circuit.Qubits))
	if err != nil {
		return err
	}

	for i, wire := range circuit.Qubits {
		e.state.result.Qubits[wire.Name] = append(e.state.result.Qubits[wire.Name], qubits[i])
	}

	for _, wire := range circuit.Clbits {
		cell := new(bool)
		e.state.clbits = append(e.state.clbits, cell)
		e.state.resolvedClbits[wire.Name] = append(e.state.resolvedClbits[wire.Name], cell)
	}

	return nil
}

func (e *executor) run(ops []ir.Op) error {
	for _, op := range ops {
		if function, ok := op.(*ir.FunctionDefinition); ok {
			if err := e.env.declare(function.Name, &binding{
				value: &definition{
					function: function,
					env:      e.env,
				},
				constant: true,
			}); err != nil {
				return err
			}
		}
	}

	for i, op := range ops {
		if err := e.tick(); err != nil {
			return err
		}

		if err := e.operation(op); err != nil {
			if errors.Is(err, errEnd) || errors.Is(err, errBreak) || errors.Is(err, errContinue) {
				return err
			}

			if _, ok := errors.AsType[*returned](err); ok {
				return err
			}

			return fmt.Errorf("operation[%d]: %w", i, err)
		}
	}

	return nil
}

func (e *executor) operation(op ir.Op) error {
	switch op := op.(type) {
	case *ir.Declaration:
		return e.declaration(op)
	case *ir.GateDefinition:
		return e.env.declare(op.Name, &binding{
			value: &definition{
				gate: op,
				env:  e.env,
			},
			constant: true,
		})
	case *ir.FunctionDefinition:
		return nil
	case *ir.GateCall:
		return e.gateCall(op)
	case *ir.Gate:
		plan, err := e.resolvedGate(op, nil)
		if err != nil {
			return err
		}

		return e.emit(plan)
	case *ir.Measurement:
		if e.collect != nil {
			return fmt.Errorf("measurement in a gate")
		}

		qubits := make([]q.Qubit, len(op.Qubits))
		for i, id := range op.Qubits {
			qubits[i] = q.Qubit(id)
		}

		bits := e.measure(qubits)
		for i, bit := range op.Clbits {
			*e.state.clbits[bit] = bits[i]
		}

		return nil
	case *ir.Reset:
		if e.collect != nil {
			return fmt.Errorf("reset in a gate")
		}

		var qubits []q.Qubit
		if op.Operand != nil {
			reg, err := e.quantum(op.Operand)
			if err != nil {
				return err
			}

			qubits = reg.qubits
		} else {
			for _, id := range op.Qubits {
				qubits = append(qubits, q.Qubit(id))
			}
		}

		e.state.result.Q.Reset(qubits...)
		return nil
	case *ir.Barrier:
		for _, operand := range op.Operands {
			if _, err := e.quantum(operand); err != nil {
				return err
			}
		}

		return nil
	case *ir.Alias:
		reg, err := e.quantum(op.Value)
		if err != nil {
			return err
		}

		return e.env.declare(op.Name, &binding{
			value:    reg,
			constant: true,
			typ: ir.Type{
				Kind: "qubit",
			},
		})
	case *ir.Assignment:
		return e.assignment(op)
	case *ir.ExpressionStatement:
		_, err := e.expr(op.Expression)
		return err
	case *ir.Block:
		return e.enclosed().run(op.Body)
	case *ir.If:
		condition, err := e.condition(op.Condition)
		if err != nil {
			return err
		}

		if condition {
			return e.enclosed().run(op.Then)
		}

		return e.enclosed().run(op.Else)
	case *ir.While:
		for {
			if err := e.tick(); err != nil {
				return err
			}

			condition, err := e.condition(op.Condition)
			if err != nil || !condition {
				return err
			}

			if err := e.enclosed().run(op.Body); err != nil && !errors.Is(err, errContinue) {
				if errors.Is(err, errBreak) {
					return nil
				}

				return err
			}
		}
	case *ir.For:
		return e.forLoop(op)
	case *ir.Switch:
		value, err := e.expr(op.Value)
		if err != nil {
			return err
		}

		var fallback []ir.Op
		for _, item := range op.Cases {
			if item.Default {
				fallback = item.Body
				continue
			}

			for _, expr := range item.Values {
				candidate, err := e.expr(expr)
				if err != nil {
					return err
				}

				equal, err := binary(value, candidate, "==")
				if err != nil {
					return err
				}

				if equal == true {
					return e.enclosed().run(item.Body)
				}
			}
		}

		return e.enclosed().run(fallback)
	case *ir.Return:
		var value any
		if op.Value != nil {
			var err error
			value, err = e.expr(op.Value)
			if err != nil {
				return err
			}
		}

		return &returned{
			value: read(value),
		}
	case *ir.Break:
		return errBreak
	case *ir.Continue:
		return errContinue
	case *ir.End:
		return errEnd
	default:
		return fmt.Errorf("unsupported operation %T", op)
	}
}

func (e *executor) forLoop(op *ir.For) error {
	run := func(value any) error {
		if err := e.tick(); err != nil {
			return err
		}

		child := e.enclosed()
		value, err := child.cast(value, op.Type)
		if err != nil {
			return err
		}

		child.env.symbols[op.Variable] = &binding{
			value:    value,
			typ:      op.Type,
			constant: true,
		}

		return child.run(op.Body)
	}

	if bounds, ok := op.Iterable.(*ir.RangeExpr); ok {
		start, step, stopValue, err := e.rangeBounds(bounds, 0, false)
		if err != nil {
			return err
		}

		for i := start; step > 0 && i <= stopValue || step < 0 && i >= stopValue; i += step {
			if err := run(i); err != nil && !errors.Is(err, errContinue) {
				if errors.Is(err, errBreak) {
					return nil
				}

				return err
			}

			if step > 0 && i > math.MaxInt64-step || step < 0 && i < math.MinInt64-step {
				break
			}
		}

		return nil
	}

	values, err := e.expr(op.Iterable)
	if err != nil {
		return err
	}

	var items []any
	switch value := read(values).(type) {
	case []any:
		items = value
	case []bool:
		for _, value := range value {
			items = append(items, value)
		}
	case *array:
		for _, item := range value.items {
			items = append(items, item.value)
		}
	default:
		return fmt.Errorf("invalid loop iterable %T", values)
	}

	for _, item := range items {
		if err := run(item); err != nil && !errors.Is(err, errContinue) {
			if errors.Is(err, errBreak) {
				return nil
			}

			return err
		}
	}

	return nil
}

func (r register) bits() []bool {
	bits := make([]bool, len(r.clbits))
	for i, cell := range r.clbits {
		bits[i] = *cell
	}

	return bits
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

func (e *executor) measure(qubits []q.Qubit) []bool {
	bits := make([]bool, len(qubits))
	if len(qubits) == 0 {
		return bits
	}

	qsim := e.state.result.Q
	qsim.Measure(qubits...)
	for i, qb := range qubits {
		bits[i] = qsim.State(qb)[0].BinaryString()[0] == "1"
	}

	return bits
}

func (e *executor) expr(expr ir.Expr) (any, error) {
	switch expr := expr.(type) {
	case *ir.Literal:
		switch expr.Kind {
		case "":
			return expr.Value, nil
		case "bitstring":
			text, ok := expr.Value.(string)
			if !ok {
				return nil, fmt.Errorf("invalid bitstring %T", expr.Value)
			}

			var bits []bool
			for _, char := range strings.Trim(text, "\"") {
				switch char {
				case '0', '1':
					bits = append(bits, char == '1')
				case '_':
				default:
					return nil, fmt.Errorf("invalid bitstring %q", text)
				}
			}

			return bits, nil
		default:
			return nil, fmt.Errorf("unsupported literal kind %q", expr.Kind)
		}
	case *ir.Identifier:
		sym, ok := e.env.get(expr.Name)
		if !ok {
			return nil, fmt.Errorf("undefined identifier %q", expr.Name)
		}

		return sym.value, nil
	case *ir.HardwareQubit:
		id, ok := e.state.result.HardwareQubits[expr.Index]
		if !ok {
			qubits, err := e.allocate(1)
			if err != nil {
				return nil, err
			}

			id = qubits[0]
			e.state.result.HardwareQubits[expr.Index] = id
		}

		return register{
			qubits: []q.Qubit{id},
		}, nil
	case *ir.UnaryExpr:
		val, err := e.expr(expr.Value)
		if err != nil {
			return nil, err
		}

		operand := read(val)
		if phase, ok := operand.(*angle.Angle); ok {
			operand = phase.Radian()
		}

		v := value.New(operand)
		var result *value.Value
		switch expr.Operator {
		case "-":
			result, err = v.Negative()
		case "!":
			result, err = v.BoolNot()
		case "~":
			result, err = v.BitNot()
		default:
			return nil, fmt.Errorf("unsupported unary operator %q", expr.Operator)
		}

		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case *ir.BinaryExpr:
		left, err := e.expr(expr.Left)
		if err != nil {
			return nil, err
		}

		// Read classical cells before the right operand can mutate them.
		left = read(left)
		if expr.Operator == "&&" || expr.Operator == "||" {
			condition, err := boolean(left)
			if err != nil {
				return nil, err
			}

			if expr.Operator == "&&" && !condition || expr.Operator == "||" && condition {
				return condition, nil
			}
		}

		right, err := e.expr(expr.Right)
		if err != nil {
			return nil, err
		}

		return binary(left, right, expr.Operator)
	case *ir.IndexExpr:
		val, err := e.expr(expr.Value)
		if err != nil {
			return nil, err
		}

		item, err := e.index(val, expr.Indices...)
		if err != nil {
			return nil, err
		}

		return item.value, nil
	case *ir.ArrayExpr:
		return e.values(expr.Values)
	case *ir.SetExpr:
		return e.values(expr.Values)
	case *ir.ConcatExpr:
		var qubits []q.Qubit
		for _, item := range expr.Values {
			reg, err := e.quantum(item)
			if err != nil {
				return nil, err
			}

			qubits = append(qubits, reg.qubits...)
		}

		if qubits == nil {
			qubits = []q.Qubit{}
		}

		return register{
			qubits: qubits,
			array:  true,
		}, nil
	case *ir.CallExpr:
		return e.call(expr)
	case *ir.CastExpr:
		val, err := e.expr(expr.Value)
		if err != nil {
			return nil, err
		}

		return e.cast(val, expr.Type)
	case *ir.MeasureExpr:
		if e.collect != nil {
			return nil, fmt.Errorf("measurement in a gate")
		}

		reg, err := e.quantum(expr.Operand)
		if err != nil {
			return nil, err
		}

		bits := e.measure(reg.qubits)
		if !reg.array {
			return bits[0], nil
		}

		return bits, nil
	default:
		return nil, fmt.Errorf("unsupported expression %T", expr)
	}
}

func (e *executor) values(exprs []ir.Expr) ([]any, error) {
	values := make([]any, len(exprs))
	for i, expr := range exprs {
		value, err := e.expr(expr)
		if err != nil {
			return nil, err
		}

		values[i] = read(value)
	}

	return values, nil
}

func (e *executor) condition(expr ir.Expr) (bool, error) {
	value, err := e.expr(expr)
	if err != nil {
		return false, err
	}

	return boolean(value)
}

func (e *executor) rangeBounds(expr *ir.RangeExpr, length int, indexed bool) (int64, int64, int64, error) {
	start, step, stop := int64(0), int64(1), int64(length-1)
	if !indexed && (expr.Start == nil || expr.Stop == nil) {
		return 0, 0, 0, fmt.Errorf("loop range requires both endpoints")
	}

	values := []*int64{&start, &step, &stop}
	for i, item := range []ir.Expr{expr.Start, expr.Step, expr.Stop} {
		if item == nil {
			continue
		}

		value, err := e.expr(item)
		if err != nil {
			return 0, 0, 0, err
		}

		n, err := integer(value)
		if err != nil {
			return 0, 0, 0, err
		}

		*values[i] = n
	}

	if step == 0 {
		return 0, 0, 0, fmt.Errorf("range step must not be zero")
	}

	if indexed && step < 0 {
		if expr.Start == nil {
			start = int64(length - 1)
		}

		if expr.Stop == nil {
			stop = 0
		}
	}

	return start, step, stop, nil
}

func (e *executor) indices(expr ir.Expr, length int) ([]int, bool, error) {
	switch expr := expr.(type) {
	case *ir.RangeExpr:
		start, step, stop, err := e.rangeBounds(expr, length, true)
		if err != nil {
			return nil, false, err
		}

		var indices []int
		for i := start; step > 0 && i <= stop || step < 0 && i >= stop; i += step {
			if i < 0 || i >= int64(length) {
				return nil, false, fmt.Errorf("index %d out of range [0:%d]", i, length)
			}

			indices = append(indices, int(i))
			if step > 0 && i > math.MaxInt64-step || step < 0 && i < math.MinInt64-step {
				break
			}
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

		if n < 0 || n >= int64(length) {
			return nil, false, fmt.Errorf("index %d out of range [0:%d]", n, length)
		}

		return []int{int(n)}, false, nil
	}
}

func (e *executor) indexArray(a *array, exprs []ir.Expr) (*binding, error) {
	if len(exprs) > len(a.typ.Dimensions) {
		return nil, fmt.Errorf("too many array indices: got=%d, rank=%d", len(exprs), len(a.typ.Dimensions))
	}

	selections := make([]arraySelection, len(exprs))
	for i, expr := range exprs {
		size, err := e.size(a.typ.Dimensions[i])
		if err != nil {
			return nil, err
		}

		indices, multiple, err := e.indices(expr, size)
		if err != nil {
			return nil, err
		}

		selections[i] = arraySelection{
			indices:  indices,
			multiple: multiple,
		}
	}

	return a.selectIndices(selections), nil
}

func (e *executor) index(val any, exprs ...ir.Expr) (*binding, error) {
	if len(exprs) == 0 {
		return nil, fmt.Errorf("index expression has no indices")
	}

	if a, ok := val.(*array); ok {
		return e.indexArray(a, exprs)
	}

	if len(exprs) > 1 {
		item, err := e.index(val, exprs[0])
		if err != nil {
			return nil, err
		}

		return e.index(item.value, exprs[1:]...)
	}

	var length int
	switch val := val.(type) {
	case register:
		length = len(val.clbits)
		if val.qubits != nil {
			length = len(val.qubits)
		}
	case []any:
		length = len(val)
	case []bool:
		length = len(val)
	default:
		return nil, fmt.Errorf("cannot index %T", val)
	}

	indices, multiple, err := e.indices(exprs[0], length)
	if err != nil {
		return nil, err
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
				value: val[indices[0]],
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

func (e *executor) size(expr ir.Expr) (int, error) {
	value, err := e.expr(expr)
	if err != nil {
		return 0, err
	}

	n, err := integer(value)
	if err != nil {
		return 0, err
	}

	if n < 0 || n > math.MaxInt {
		return 0, fmt.Errorf("invalid size %d", n)
	}

	return int(n), nil
}

func (e *executor) resolveType(typ ir.Type) (ir.Type, error) {
	if typ.Size != nil {
		size, err := e.size(typ.Size)
		if err != nil {
			return ir.Type{}, err
		}

		typ.Size = &ir.Literal{
			Value: int64(size),
		}
	}

	if typ.Element != nil {
		element, err := e.resolveType(*typ.Element)
		if err != nil {
			return ir.Type{}, err
		}

		typ.Element = &element
	}

	dimensions := make([]ir.Expr, len(typ.Dimensions))
	for i, expr := range typ.Dimensions {
		size, err := e.size(expr)
		if err != nil {
			return ir.Type{}, err
		}

		dimensions[i] = &ir.Literal{
			Value: int64(size),
		}
	}

	typ.Dimensions = dimensions
	return typ, nil
}

func (e *executor) cast(val any, typ ir.Type) (any, error) {
	val = read(val)
	if typ.Kind == "array" {
		var values []any
		switch val := val.(type) {
		case nil:
		case []any:
			values = val
		case *array:
			for _, item := range val.items {
				values = append(values, item.value)
			}
		default:
			return nil, fmt.Errorf("expected array, got %T", val)
		}

		if len(typ.Dimensions) == 0 || typ.Element == nil {
			return nil, fmt.Errorf("array requires dimensions and element type")
		}

		size, err := e.size(typ.Dimensions[0])
		if err != nil {
			return nil, err
		}

		if val != nil && len(values) != size {
			return nil, fmt.Errorf("array size mismatch: got=%d, want=%d", len(values), size)
		}

		element := *typ.Element
		if len(typ.Dimensions) > 1 {
			element = typ
			element.Dimensions = typ.Dimensions[1:]
		}

		items := make([]*binding, size)
		for i := range size {
			var item any
			if val != nil {
				item = values[i]
			}

			value, err := e.cast(item, element)
			if err != nil {
				return nil, err
			}

			if element.Kind == "bit" {
				value = classical(value, element.Size != nil)
			}

			items[i] = &binding{
				value: value,
				typ:   element,
			}
		}

		return &array{
			items: items,
			typ:   typ,
		}, nil
	}

	if typ.Kind == "qubit" {
		reg, ok := val.(register)
		if !ok || reg.qubits == nil {
			return nil, fmt.Errorf("expected qubit, got %T", val)
		}

		if typ.Size == nil && (reg.array || len(reg.qubits) != 1) {
			return nil, fmt.Errorf("expected scalar qubit")
		}

		if typ.Size != nil {
			size, err := e.size(typ.Size)
			if err != nil {
				return nil, err
			}

			if !reg.array || len(reg.qubits) != size {
				return nil, fmt.Errorf("qubit array size mismatch")
			}
		}

		return reg, nil
	}

	if typ.Kind == "bit" {
		if phase, ok := val.(*angle.Angle); ok {
			if typ.Size == nil {
				return nil, fmt.Errorf("angle to bit requires an explicit width")
			}

			size, err := e.size(typ.Size)
			if err != nil {
				return nil, err
			}

			if size != int(phase.Bits) {
				return nil, fmt.Errorf("angle to bit width mismatch: got=%d, want=%d", phase.Bits, size)
			}

			bits := make([]bool, size)
			for i := range size {
				bits[size-1-i] = phase.K>>i&1 != 0
			}

			return bits, nil
		}

		if typ.Size == nil {
			if val == nil {
				return false, nil
			}

			if bits, ok := val.([]bool); ok {
				if len(bits) != 1 {
					return nil, fmt.Errorf("expected scalar bit")
				}

				return bits[0], nil
			}

			return boolean(val)
		}

		size, err := e.size(typ.Size)
		if err != nil {
			return nil, err
		}

		bits := make([]bool, size)
		if val == nil {
			return bits, nil
		}

		if src, ok := val.([]bool); ok {
			if len(src) != size {
				return nil, fmt.Errorf("bit array size mismatch: got=%d, want=%d", len(src), size)
			}

			copy(bits, src)
			return bits, nil
		}

		n, err := integer(val)
		if err != nil {
			return nil, err
		}

		for i := range size {
			bits[size-1-i] = i < 64 && (uint64(n)>>i)&1 != 0
		}

		return bits, nil
	}

	if typ.Kind == "bool" {
		if val == nil {
			return false, nil
		}

		return boolean(val)
	}

	if val == nil {
		val = int64(0)
	}

	if typ.Kind == "complex" || typ.Kind == "duration" || typ.Kind == "stretch" {
		return nil, fmt.Errorf("unsupported runtime type %q", typ.Kind)
	}

	n, err := number(val)
	if err != nil {
		return nil, err
	}

	switch typ.Kind {
	case "float", "angle":
		if typ.Size != nil {
			size, err := e.size(typ.Size)
			if err != nil {
				return nil, err
			}

			if typ.Kind == "float" && size != 32 && size != 64 || typ.Kind == "angle" && (size < 1 || size > 64) {
				return nil, fmt.Errorf("unsupported %s width %d", typ.Kind, size)
			}

			if typ.Kind == "float" && size == 32 {
				return float64(float32(n)), nil
			}

			if typ.Kind == "angle" {
				if bits, ok := val.([]bool); ok {
					if len(bits) != size {
						return nil, fmt.Errorf("bit to angle width mismatch: got=%d, want=%d", len(bits), size)
					}

					encoded, err := bitInteger(bits)
					if err != nil {
						return nil, err
					}

					// Preserve all encoded bits, including those beyond float64's
					// precision, through assignments and subroutine arguments.
					return &angle.Angle{
						Bits:      uint(size),
						K:         encoded,
						BitString: fmt.Sprintf("%0*b", size, encoded),
					}, nil
				}

				if phase, ok := val.(*angle.Angle); ok && phase.Bits == uint(size) {
					return phase, nil
				}

				return angle.New(uint(size), n).Radian(), nil
			}
		}

		return n, nil
	case "int", "uint":
		width := 64
		if typ.Size != nil {
			size, err := e.size(typ.Size)
			if err != nil {
				return nil, err
			}

			width = size
		}

		if width < 1 || width > 64 {
			return nil, fmt.Errorf("unsupported integer width %d", width)
		}

		var bits uint64
		switch val := val.(type) {
		case int64:
			bits = uint64(val)
		case uint:
			bits = uint64(val)
		case []bool:
			for _, bit := range val {
				bits <<= 1
				if bit {
					bits++
				}
			}
		default:
			if n < math.MinInt64 || n >= math.Exp2(64) {
				return nil, fmt.Errorf("integer out of range")
			}

			if n < 0 {
				bits = uint64(int64(n))
			} else {
				bits = uint64(n)
			}
		}

		bits &= math.MaxUint64 >> (64 - width)
		if typ.Kind == "uint" {
			return uint(bits), nil
		}

		if width < 64 && bits&(1<<(width-1)) != 0 {
			bits |= math.MaxUint64 << width
		}

		return int64(bits), nil
	default:
		return nil, fmt.Errorf("unsupported runtime type %q", typ.Kind)
	}
}

func (e *executor) declaration(op *ir.Declaration) error {
	if _, ok := e.env.symbols[op.Name]; ok {
		return fmt.Errorf("%q redeclared", op.Name)
	}
	typ, err := e.resolveType(op.Type)
	if err != nil {
		return err
	}

	if typ.Kind == "qubit" {
		size := 1
		if typ.Size != nil {
			n, err := e.size(typ.Size)
			if err != nil {
				return err
			}

			size = n
		}

		qubits, err := e.allocate(size)
		if err != nil {
			return err
		}

		err = e.env.declare(op.Name, &binding{
			value: register{
				qubits: qubits,
				array:  typ.Size != nil,
			},
			typ:      typ,
			constant: true,
		})
		if err == nil && e.env.outer == nil {
			e.state.result.QubitOrder = append(e.state.result.QubitOrder, op.Name)
		}
		return err
	}

	var val any
	if op.Input {
		input, ok := e.state.inputs[op.Name]
		if !ok {
			return fmt.Errorf("missing input %q", op.Name)
		}

		val = input
	} else if op.Value != nil {
		value, err := e.expr(op.Value)
		if err != nil {
			return err
		}

		val = value
	}

	converted, err := e.cast(val, typ)
	if err != nil {
		return err
	}

	if typ.Kind == "bit" {
		converted = classical(converted, typ.Size != nil)
	}

	return e.env.declare(op.Name, &binding{
		value:    converted,
		typ:      typ,
		constant: op.Constant || op.Input,
	})
}

func (e *executor) target(expr ir.Expr) (*binding, error) {
	switch expr := expr.(type) {
	case *ir.Identifier:
		sym, ok := e.env.get(expr.Name)
		if !ok {
			return nil, fmt.Errorf("undefined assignment target %q", expr.Name)
		}

		if sym.constant {
			return nil, fmt.Errorf("cannot assign to constant %q", expr.Name)
		}

		return sym, nil
	case *ir.IndexExpr:
		sym, err := e.target(expr.Value)
		if err != nil {
			return nil, err
		}

		return e.index(sym.value, expr.Indices...)
	default:
		return nil, fmt.Errorf("invalid assignment target %T", expr)
	}
}

func (e *executor) assignment(op *ir.Assignment) error {
	target, err := e.target(op.Target)
	if err != nil {
		return err
	}

	var left any
	if op.Operator != "=" {
		left = read(target.value)
	}

	val, err := e.expr(op.Value)
	if err != nil {
		return err
	}

	if op.Operator != "=" {
		updated, err := binary(left, val, strings.TrimSuffix(op.Operator, "="))
		if err != nil {
			return err
		}

		val = updated
	}

	return e.store(target, val)
}

func (e *executor) store(target *binding, val any) error {
	if reg, ok := target.value.(register); ok {
		if reg.qubits != nil {
			return fmt.Errorf("cannot assign a quantum register")
		}

		typ := ir.Type{
			Kind: "bit",
		}
		if reg.array {
			typ.Size = &ir.Literal{
				Value: int64(len(reg.clbits)),
			}
		}

		converted, err := e.cast(val, typ)
		if err != nil {
			return err
		}

		bits, ok := converted.([]bool)
		if !ok {
			bits = []bool{converted.(bool)}
		}

		for i, bit := range bits {
			*reg.clbits[i] = bit
		}

		return nil
	}

	if dst, ok := target.value.(*array); ok {
		var src []any
		switch val := read(val).(type) {
		case *array:
			for _, item := range val.items {
				src = append(src, snapshot(item.value))
			}
		case []any:
			src = val
		default:
			return fmt.Errorf("expected array assignment, got %T", val)
		}

		if len(dst.items) != len(src) {
			return fmt.Errorf("array assignment size mismatch")
		}

		// Convert into a temporary array before changing any referenced cells.
		converted := make([]any, len(src))
		for i, item := range src {
			value, err := e.cast(item, dst.items[i].typ)
			if err != nil {
				return err
			}

			converted[i] = value
		}

		for i, item := range converted {
			if err := e.store(dst.items[i], item); err != nil {
				return err
			}
		}

		return nil
	}

	converted, err := e.cast(val, target.typ)
	if err != nil {
		return err
	}

	target.value = converted
	return nil
}

func (e *executor) call(expr *ir.CallExpr) (any, error) {
	if sym, ok := e.env.get(expr.Name); ok {
		def, ok := sym.value.(*definition)
		if !ok || def.function == nil {
			return nil, fmt.Errorf("%q is not a function", expr.Name)
		}

		if e.calls >= 256 {
			return nil, fmt.Errorf("function recursion limit exceeded")
		}

		if len(expr.Args) != len(def.function.Params) {
			return nil, fmt.Errorf("%q argument count mismatch", expr.Name)
		}

		args := make([]any, len(expr.Args))
		for i, arg := range expr.Args {
			val, err := e.expr(arg)
			if err != nil {
				return nil, err
			}

			// Classical register parameters are passed by value; arrays and
			// quantum registers retain their references.
			args[i] = read(val)
		}

		child := *e
		child.env = newScope(def.env)
		child.calls++
		for i, param := range def.function.Params {
			typ, err := child.resolveType(param.Type)
			if err != nil {
				return nil, err
			}

			var val any
			if typ.Kind == "array" {
				arr, ok := args[i].(*array)
				if !ok {
					return nil, fmt.Errorf("array parameter %q requires an array reference", param.Name)
				}

				if !typ.ReadOnly && e.readOnly(expr.Args[i]) {
					return nil, fmt.Errorf("cannot pass a readonly array to mutable parameter %q", param.Name)
				}

				if err := child.arrayArgument(arr, typ); err != nil {
					return nil, err
				}

				val = arr
			} else {
				converted, err := child.cast(args[i], typ)
				if err != nil {
					return nil, err
				}

				val = converted
				if typ.Kind == "bit" {
					val = classical(converted, typ.Size != nil)
				}
			}

			child.env.symbols[param.Name] = &binding{
				value:    val,
				typ:      typ,
				constant: typ.ReadOnly || typ.Kind == "qubit",
			}
		}

		err := child.run(def.function.Body)
		if ret, ok := errors.AsType[*returned](err); ok {
			if def.function.ReturnType == nil {
				if ret.value != nil {
					return nil, fmt.Errorf("void function returned a value")
				}

				return nil, nil
			}

			if ret.value == nil {
				return nil, fmt.Errorf("missing return value")
			}

			return child.cast(ret.value, *def.function.ReturnType)
		}

		if err != nil {
			return nil, err
		}

		if def.function.ReturnType != nil {
			return nil, fmt.Errorf("function %q did not return a value", expr.Name)
		}

		return nil, nil
	}

	args, err := e.values(expr.Args)
	if err != nil {
		return nil, err
	}

	if expr.Name == "mod" {
		if len(args) != 2 {
			return nil, fmt.Errorf("mod expects two arguments")
		}

		_, leftFloat := args[0].(float64)
		_, rightFloat := args[1].(float64)
		if leftFloat || rightFloat {
			left, err := number(args[0])
			if err != nil {
				return nil, err
			}
			right, err := number(args[1])
			if err != nil {
				return nil, err
			}
			result := math.Mod(left, right)
			if math.IsNaN(result) {
				return nil, fmt.Errorf("mod produced a non-finite result")
			}
			return result, nil
		}
		return binary(args[0], args[1], "%")
	}

	functions := map[string]func(float64) float64{
		"sin":     math.Sin,
		"cos":     math.Cos,
		"tan":     math.Tan,
		"arcsin":  math.Asin,
		"arccos":  math.Acos,
		"arctan":  math.Atan,
		"ceiling": math.Ceil,
		"floor":   math.Floor,
		"sqrt":    math.Sqrt,
		"exp":     math.Exp,
		"log":     math.Log,
	}

	function, ok := functions[expr.Name]
	if !ok || len(args) != 1 {
		return nil, fmt.Errorf("unknown function or invalid arity: %q", expr.Name)
	}

	n, err := number(args[0])
	if err != nil {
		return nil, err
	}

	result := function(n)
	if math.IsNaN(result) || math.IsInf(result, 0) {
		return nil, fmt.Errorf("%s produced a non-finite result", expr.Name)
	}

	return result, nil
}

func (e *executor) arrayArgument(arr *array, typ ir.Type) error {
	var dimensions []int
	for _, expr := range arr.typ.Dimensions {
		size, err := e.size(expr)
		if err != nil {
			return err
		}

		dimensions = append(dimensions, size)
	}

	if typ.Rank != nil {
		rank, err := e.size(typ.Rank)
		if err != nil {
			return err
		}

		if rank != len(dimensions) {
			return fmt.Errorf("array rank mismatch")
		}
	} else {
		if len(typ.Dimensions) != len(dimensions) {
			return fmt.Errorf("array rank mismatch")
		}

		for i, expr := range typ.Dimensions {
			size, err := e.size(expr)
			if err != nil {
				return err
			}

			if size != dimensions[i] {
				return fmt.Errorf("array dimension mismatch")
			}
		}
	}

	if !reflect.DeepEqual(arr.typ.Element, typ.Element) {
		return fmt.Errorf("array element type mismatch")
	}

	return nil
}

func (e *executor) emit(plan *unitary) error {
	if e.collect != nil {
		*e.collect = append(*e.collect, plan)
		return nil
	}

	qsim := e.state.result.Q
	return plan.apply(qsim.Amplitude(), qsim.NumQubits(), nil, e.tick)
}

func (e *executor) gateCall(op *ir.GateCall) error {
	if op.Duration != nil {
		return fmt.Errorf("gate durations are not supported by the state-vector executor")
	}

	params := make([]float64, len(op.Params))
	for i, expr := range op.Params {
		val, err := e.expr(expr)
		if err != nil {
			return err
		}

		n, err := number(val)
		if err != nil {
			return err
		}

		params[i] = n
	}

	mods := make([]ir.Modifier, len(op.Modifiers))
	var count int
	for i, mod := range op.Modifiers {
		mods[i].Kind = mod.Kind
		if mod.Kind == ir.Inv {
			continue
		}

		val, err := e.expr(mod.Argument)
		if err != nil {
			return err
		}

		if mod.Kind == ir.Pow {
			n, err := number(val)
			if err != nil {
				return err
			}

			mods[i].Power = n
			continue
		}

		n, err := integer(val)
		if err != nil {
			return err
		}

		if n < 1 || n > int64(len(op.Operands)-count) {
			return fmt.Errorf("invalid control count %d", n)
		}

		mods[i].Count = int(n)
		count += int(n)
	}

	registers := make([]register, len(op.Operands))
	broadcast := -1
	for i, operand := range op.Operands {
		reg, err := e.quantum(operand)
		if err != nil {
			return err
		}

		registers[i] = reg
		if !reg.array {
			continue
		}

		if broadcast >= 0 && broadcast != len(reg.qubits) {
			return fmt.Errorf("gate broadcast size mismatch")
		}

		broadcast = len(reg.qubits)
	}

	if broadcast < 0 {
		broadcast = 1
	}

	for i := range broadcast {
		qubits := make([]q.Qubit, len(registers))
		seen := make(map[q.Qubit]bool)
		for j, reg := range registers {
			index := 0
			if reg.array {
				index = i
			}

			qubits[j] = reg.qubits[index]
			if seen[qubits[j]] {
				return fmt.Errorf("duplicate gate operand %d", qubits[j])
			}

			seen[qubits[j]] = true
		}

		if count > len(qubits) {
			return fmt.Errorf("not enough control operands")
		}

		plan, err := e.namedGate(op.Name, params, qubits[count:])
		if err != nil {
			return err
		}

		decorated, err := e.decorate(plan, mods, qubits)
		if err != nil {
			return err
		}

		if err := e.emit(decorated); err != nil {
			return err
		}
	}

	return nil
}

func (e *executor) namedGate(name string, params []float64, targets []q.Qubit) (*unitary, error) {
	sym, ok := e.env.get(name)
	if !ok {
		return primitive(name, params, targets)
	}

	def, ok := sym.value.(*definition)
	if !ok || def.gate == nil {
		return nil, fmt.Errorf("%q is not a gate", name)
	}

	if len(params) != len(def.gate.Params) || len(targets) != len(def.gate.Qubits) {
		return nil, fmt.Errorf("%s: gate parameter or qubit count mismatch", name)
	}

	if e.calls >= 256 {
		return nil, fmt.Errorf("gate recursion limit exceeded")
	}

	var body []*unitary
	child := *e
	child.env = newScope(def.env)
	child.collect = &body
	child.calls++
	for i, name := range def.gate.Params {
		child.env.symbols[name] = &binding{
			value:    params[i],
			constant: true,
		}
	}

	for i, name := range def.gate.Qubits {
		child.env.symbols[name] = &binding{
			value: register{
				qubits: []q.Qubit{targets[i]},
			},
			constant: true,
		}
	}

	if err := child.run(def.gate.Body); err != nil {
		return nil, err
	}

	return &unitary{
		body:   body,
		repeat: 1,
	}, nil
}

func (e *executor) resolvedGate(op *ir.Gate, mapping []q.Qubit) (*unitary, error) {
	qubits := make([]q.Qubit, len(op.Qubits))
	for i, id := range op.Qubits {
		qubits[i] = q.Qubit(id)
		if mapping != nil {
			qubits[i] = mapping[id]
		}
	}

	controls, err := op.Controls()
	if err != nil {
		return nil, err
	}

	targets := qubits[len(controls):]
	var plan *unitary
	if op.Body == nil {
		base, err := primitive(op.Name, op.Params, targets)
		if err != nil {
			return nil, err
		}

		plan = base
	} else {
		plan = &unitary{
			repeat: 1,
		}
		for _, operation := range op.Body {
			if _, ok := operation.(*ir.Barrier); ok {
				continue
			}

			gate, ok := operation.(*ir.Gate)
			if !ok {
				return nil, fmt.Errorf("non-unitary operation in resolved gate")
			}

			child, err := e.resolvedGate(gate, targets)
			if err != nil {
				return nil, err
			}

			plan.body = append(plan.body, child)
		}
	}

	return e.decorate(plan, op.Modifiers, qubits)
}

func (e *executor) decorate(plan *unitary, mods []ir.Modifier, qubits []q.Qubit) (*unitary, error) {
	ids := make([]ir.Qubit, len(qubits))
	for i, id := range qubits {
		ids[i] = ir.Qubit(id)
	}

	gate := &ir.Gate{
		Qubits:    ids,
		Modifiers: mods,
	}
	controls, err := gate.Controls()
	if err != nil {
		return nil, err
	}

	// Control commutes with inverse and spectral powers. Keeping controls on
	// the outside also preserves the controlled global phase of a composite.
	for _, mod := range slices.Backward(mods) {
		switch mod.Kind {
		case ir.Inv:
			plan = plan.inverse()
		case ir.Pow:
			powered, err := e.power(plan, mod.Power)
			if err != nil {
				return nil, err
			}

			plan = powered
		}
	}

	return &unitary{
		body:     []*unitary{plan},
		controls: controls,
		repeat:   1,
	}, nil
}

func (e *executor) power(plan *unitary, exponent float64) (*unitary, error) {
	if math.IsNaN(exponent) || math.IsInf(exponent, 0) {
		return nil, fmt.Errorf("non-finite gate power")
	}

	if math.Trunc(exponent) == exponent {
		if exponent < 0 {
			plan = plan.inverse()
			exponent = -exponent
		}

		if exponent >= math.Exp2(64) {
			return nil, fmt.Errorf("gate repetition count out of range")
		}

		return &unitary{
			body:   []*unitary{plan},
			repeat: uint64(exponent),
		}, nil
	}

	qubits := plan.qubits()
	// Fractional composite powers require a dense local matrix, unlike
	// ordinary execution, which applies each instruction to the state vector.
	if limit := e.state.maxFractionalPowerQubits; limit > 0 && len(qubits) > limit {
		return nil, fmt.Errorf("fractional power supports at most %d local qubits", limit)
	}

	indices := make(map[q.Qubit]q.Qubit)
	for i, id := range qubits {
		indices[id] = q.Qubit(i)
	}

	local := plan.remap(indices)
	dim := 1 << len(qubits)
	m := matrix.Zero(dim, dim)
	for col := range dim {
		amplitude := make([]complex128, dim)
		amplitude[col] = 1
		if err := local.apply(amplitude, len(qubits), nil, e.tick); err != nil {
			return nil, err
		}

		for row, value := range amplitude {
			m.Set(row, col, value)
		}
	}

	powered, err := Pow(m, exponent)
	if err != nil {
		return nil, err
	}

	return &unitary{
		matrix:  powered,
		targets: qubits,
		repeat:  1,
	}, nil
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

func (e *executor) clone() *executor {
	// Preserve shared cells, array references, and lexical definition scopes.
	cells := make(map[*bool]*bool)
	bindings := make(map[*binding]*binding)
	arrays := make(map[*array]*array)
	scopes := make(map[*scope]*scope)
	cloneCell := func(old *bool) *bool {
		if cell, ok := cells[old]; ok {
			return cell
		}

		cell := new(bool)
		*cell = *old
		cells[old] = cell
		return cell
	}

	var cloneScope func(*scope) *scope
	var cloneBinding func(*binding) *binding
	var cloneValue func(any) any

	cloneScope = func(old *scope) *scope {
		if old == nil {
			return nil
		}

		if scope, ok := scopes[old]; ok {
			return scope
		}

		next := newScope(nil)
		scopes[old] = next
		next.outer = cloneScope(old.outer)
		for name, sym := range old.symbols {
			next.symbols[name] = cloneBinding(sym)
		}

		return next
	}

	cloneBinding = func(old *binding) *binding {
		if sym, ok := bindings[old]; ok {
			return sym
		}

		next := *old
		bindings[old] = &next
		next.value = cloneValue(old.value)
		return &next
	}

	cloneValue = func(old any) any {
		switch value := old.(type) {
		case register:
			next := value
			next.qubits = slices.Clone(value.qubits)
			if value.clbits != nil {
				next.clbits = make([]*bool, len(value.clbits))
				for i, cell := range value.clbits {
					next.clbits[i] = cloneCell(cell)
				}
			}

			return next
		case *array:
			if next, ok := arrays[value]; ok {
				return next
			}
			next := &array{typ: value.typ, items: make([]*binding, len(value.items))}
			arrays[value] = next
			for i, sym := range value.items {
				next.items[i] = cloneBinding(sym)
			}

			return next
		case *definition:
			next := *value
			next.env = cloneScope(value.env)
			return &next
		default:
			return old
		}
	}

	next := *e
	state := *e.state
	next.state = &state
	result := *e.state.result
	state.result = &result
	result.Q = result.Q.Clone()
	result.Qubits = make(map[string][]q.Qubit)
	result.Clbits = make(map[string][]bool)
	result.Variables = make(map[string]any)
	result.HardwareQubits = maps.Clone(result.HardwareQubits)
	result.QubitOrder = slices.Clone(result.QubitOrder)
	state.clbits = make([]*bool, len(e.state.clbits))
	state.resolvedClbits = make(map[string][]*bool)
	next.env = cloneScope(e.env)
	for i, cell := range e.state.clbits {
		state.clbits[i] = cloneCell(cell)
	}

	return &next
}

func read(value any) any {
	if reg, ok := value.(register); ok && reg.qubits == nil {
		if !reg.array {
			return *reg.clbits[0]
		}

		return reg.bits()
	}

	return value
}

func snapshot(value any) any {
	if phase, ok := value.(*angle.Angle); ok {
		return phase.Radian()
	}

	if value, ok := value.(*array); ok {
		items := make([]any, len(value.items))
		for i, item := range value.items {
			items[i] = snapshot(item.value)
		}

		return items
	}

	return read(value)
}

func number(val any) (float64, error) {
	switch val := read(val).(type) {
	case *angle.Angle:
		return val.Radian(), nil
	case float64:
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return 0, fmt.Errorf("non-finite number")
		}

		return val, nil
	case int:
		return float64(val), nil
	case int64:
		return float64(val), nil
	case uint:
		return float64(val), nil
	case bool:
		if val {
			return 1, nil
		}

		return 0, nil
	case []bool:
		var n float64
		for _, bit := range val {
			n *= 2
			if bit {
				n++
			}
		}

		return n, nil
	default:
		return 0, fmt.Errorf("expected a number, got %T", val)
	}
}

func integer(val any) (int64, error) {
	switch val := read(val).(type) {
	case int64:
		return val, nil
	case int:
		return int64(val), nil
	case uint:
		if val > math.MaxInt64 {
			return 0, fmt.Errorf("integer out of range")
		}

		return int64(val), nil
	default:
		return 0, fmt.Errorf("expected an integer, got %T", val)
	}
}

func boolean(val any) (bool, error) {
	if val, ok := read(val).(bool); ok {
		return val, nil
	}

	if bits, ok := read(val).([]bool); ok {
		return slices.Contains(bits, true), nil
	}

	n, err := number(val)
	return n != 0, err
}

func binary(left, right any, operator string) (any, error) {
	left, right = read(left), read(right)
	if phase, ok := left.(*angle.Angle); ok {
		left = phase.Radian()
	}

	if phase, ok := right.(*angle.Angle); ok {
		right = phase.Radian()
	}

	if operator == "&&" || operator == "||" {
		a, err := boolean(left)
		if err != nil {
			return nil, err
		}

		b, err := boolean(right)
		if err != nil {
			return nil, err
		}

		if operator == "&&" {
			return a && b, nil
		}

		return a || b, nil
	}

	if operator == "==" || operator == "!=" {
		if _, ok := left.([]bool); ok {
			if bits, ok := right.([]bool); ok {
				return reflect.DeepEqual(left, bits) == (operator == "=="), nil
			}

			n, err := bitInteger(left.([]bool))
			if err != nil {
				return nil, err
			}

			left = n
		}

		if _, ok := right.([]bool); ok {
			n, err := bitInteger(right.([]bool))
			if err != nil {
				return nil, err
			}

			right = n
		}
	}

	if operator == "==" || operator == "!=" {
		if x, ok := left.(bool); ok {
			if _, ok := right.(bool); !ok {
				left = int64(0)
				if x {
					left = int64(1)
				}
			}
		}

		if x, ok := right.(bool); ok {
			if _, ok := left.(bool); !ok {
				right = int64(0)
				if x {
					right = int64(1)
				}
			}
		}
	}

	if _, ok := left.(uint); ok {
		if n, ok := right.(int64); ok && n >= 0 {
			right = uint(n)
		}
	}

	if _, ok := right.(uint); ok {
		if n, ok := left.(int64); ok && n >= 0 {
			left = uint(n)
		}
	}

	a, b := value.New(left), value.New(right)
	switch operator {
	case "+":
		result, err := a.Add(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "-":
		result, err := a.Sub(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "*":
		result, err := a.Mul(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "/", "%":
		if n, err := number(right); err == nil && n == 0 {
			return nil, fmt.Errorf("division by zero")
		}

		if operator == "/" {
			result, err := a.Div(b)
			if err != nil {
				return nil, err
			}

			return result.Value(), nil
		}

		result, err := a.Mod(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "**":
		if x, ok := left.(int64); ok {
			if y, ok := right.(int64); ok && y >= 0 {
				var result int64 = 1
				for y > 0 {
					if y&1 == 1 {
						result *= x
					}
					x *= x
					y >>= 1
				}
				return result, nil
			}
		}

		x, err := number(left)
		if err != nil {
			return nil, err
		}

		y, err := number(right)
		if err != nil {
			return nil, err
		}

		power := math.Pow(x, y)
		if math.IsNaN(power) || math.IsInf(power, 0) {
			return nil, fmt.Errorf("invalid power")
		}

		if _, ok := left.(int64); ok && y >= 0 && math.Trunc(y) == y && power < math.MaxInt64 && power >= math.MinInt64 {
			return int64(power), nil
		}

		return power, nil
	case "==":
		result, err := a.Eq(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "!=":
		result, err := a.NotEq(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "<":
		result, err := a.LessThan(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "<=":
		result, err := a.LessThanOrEqual(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case ">":
		result, err := a.GreaterThan(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case ">=":
		result, err := a.GreaterThanOrEqual(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "&":
		result, err := a.BitAnd(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "|":
		result, err := a.BitOr(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "^":
		result, err := a.BitXor(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "<<":
		result, err := a.ShiftLeft(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case ">>":
		result, err := a.ShiftRight(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	default:
		return nil, fmt.Errorf("unsupported binary operator %q", operator)
	}
}

func classical(val any, multiple bool) register {
	bits, ok := val.([]bool)
	if !ok {
		bits = []bool{val.(bool)}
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

func bitInteger(bits []bool) (uint, error) {
	if len(bits) > 64 {
		return 0, fmt.Errorf("bit register exceeds 64-bit numeric capacity")
	}

	var n uint
	for _, bit := range bits {
		n <<= 1
		if bit {
			n++
		}
	}

	return n, nil
}
