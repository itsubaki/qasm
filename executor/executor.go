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
	// Resolved wire names are listed once, in order of first appearance.
	QubitOrder []string
	// QubitArrays lists global quantum array names, including aliases.
	QubitArrays []string
	// Names lists global symbols, including definitions and built-in constants.
	Names []string
}

type binding struct {
	order       int
	value       any
	typ         ir.Type
	constant    bool
	compileTime bool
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
	// A definition sees only constants and callables through this declaration.
	captureLimit int
	outer        *scope
	symbols      map[string]*binding
}

func (s *scope) get(name string) (*binding, bool) {
	if s.symbols == nil {
		sym, ok := s.outer.symbols[name]
		if !ok || sym.order > s.captureLimit {
			return nil, false
		}
		if _, callable := sym.value.(*definition); !callable && !sym.compileTime {
			return nil, false
		}
		return sym, true
	}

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

	sym.order = len(s.symbols) + 1
	s.symbols[name] = sym
	return nil
}

func newScope(outer *scope) *scope {
	return &scope{
		outer:   outer,
		symbols: make(map[string]*binding),
	}
}

// Match the compiler's definition scope for circuits supplied directly as IR.
// Only constants and definitions already in scope can be captured.
func (s *scope) definitionScope() *scope {
	// Scopes are append-only. Share the table instead of copying its prefix
	// for every definition and every subsequent session fragment.
	return &scope{outer: s, captureLimit: len(s.symbols)}
}

type executor struct {
	gateTargets    []q.Qubit
	returnType     ir.Type
	state          *state
	env            *scope
	collect        *[]*unitary
	inGateFunction bool
	calls          int
}

func (e *executor) clone() *executor {
	return newCloner().executor(e)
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

	if err := e.execute(circuit.Ops); err != nil && !errors.Is(err, errEnd) {
		return nil, err
	}

	return e.result(e.state.result), nil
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
			value:       value,
			constant:    true,
			compileTime: true,
		}
	}

	return e
}

func (e *executor) result(result *Result) *Result {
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
		if _, ok := e.state.result.Qubits[wire.Name]; !ok {
			e.state.result.QubitOrder = append(e.state.result.QubitOrder, wire.Name)
		}

		e.state.result.Qubits[wire.Name] = append(e.state.result.Qubits[wire.Name], qubits[i])
	}

	for _, wire := range circuit.Clbits {
		cell := new(bool)
		e.state.clbits = append(e.state.clbits, cell)
		e.state.resolvedClbits[wire.Name] = append(e.state.resolvedClbits[wire.Name], cell)
	}

	return nil
}

func (e *executor) execute(ops []ir.Op) error {
	if err := e.enclosed().checkBlock(ops); err != nil {
		return err
	}

	return e.run(ops)
}

func (e *executor) checkWidth(typ ir.Type) error {
	if typ.Kind != "qubit" && !e.constantExpr(typ.Size) {
		return fmt.Errorf("%s size requires a constant expression", typ.Kind)
	}

	if !e.constantExpr(typ.Rank) {
		return fmt.Errorf("array rank requires a constant expression")
	}
	if err := e.checkCasts(typ.Dimensions...); err != nil {
		return err
	}
	if typ.Kind == "qubit" {
		return e.checkCasts(typ.Size)
	}

	if typ.Element != nil {
		return e.checkWidth(*typ.Element)
	}

	return nil
}

// Inspect cast types without evaluating values, including short-circuited operands.
func (e *executor) checkCasts(exprs ...ir.Expr) error {
	for _, expr := range exprs {
		var err error
		switch x := expr.(type) {
		case *ir.CastExpr:
			if err = e.checkWidth(x.Type); err == nil {
				err = e.checkCasts(x.Value)
			}
		case *ir.UnaryExpr:
			err = e.checkCasts(x.Value)
		case *ir.BinaryExpr:
			err = e.checkCasts(x.Left, x.Right)
		case *ir.IndexExpr:
			if err = e.checkCasts(x.Value); err == nil {
				err = e.checkCasts(x.Indices...)
			}
		case *ir.RangeExpr:
			err = e.checkCasts(x.Start, x.Step, x.Stop)
		case *ir.ArrayExpr:
			err = e.checkCasts(x.Values...)
		case *ir.SetExpr:
			err = e.checkCasts(x.Values...)
		case *ir.ConcatExpr:
			err = e.checkCasts(x.Values...)
		case *ir.CallExpr:
			err = e.checkCasts(x.Args...)
		case *ir.MeasureExpr:
			err = e.checkCasts(x.Operand)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Check static constraints even in skipped branches and uncalled functions.
// Only constants need values. Other names shadow outer constants without
// allocating registers, reading inputs or running user code.
func (e *executor) checkBlock(ops []ir.Op) error {
	for i, op := range ops {
		if err := e.checkOp(op); err != nil {
			return fmt.Errorf("operation[%d]: %w", i, err)
		}
	}

	return nil
}

func (e *executor) checkOp(op ir.Op) error {
	switch op := op.(type) {
	case *ir.Declaration:
		if op.Constant && !op.Input && op.Type.Kind != "qubit" {
			return e.declaration(op)
		}

		if err := e.checkWidth(op.Type); err != nil {
			return err
		}

		if err := e.checkCasts(op.Value); err != nil {
			return err
		}
		e.env.symbols[op.Name] = &binding{typ: op.Type}
	case *ir.Alias:
		if err := e.checkCasts(op.Value); err != nil {
			return err
		}
		e.env.symbols[op.Name] = &binding{}
	case *ir.Assignment:
		return e.checkCasts(op.Target, op.Value)
	case *ir.ExpressionStatement:
		return e.checkCasts(op.Expression)
	case *ir.Return:
		return e.checkCasts(op.Value)
	case *ir.Reset:
		return e.checkCasts(op.Operand)
	case *ir.Barrier:
		return e.checkCasts(op.Operands...)
	case *ir.Nop:
		return e.checkCasts(op.Operands...)
	case *ir.GateCall:
		if err := e.checkCasts(op.Params...); err != nil {
			return err
		}
		if err := e.checkCasts(op.Operands...); err != nil {
			return err
		}
		remaining := len(op.Operands)
		for _, mod := range op.Modifiers {
			if mod.Kind != ir.Ctrl && mod.Kind != ir.NegCtrl {
				if err := e.checkCasts(mod.Argument); err != nil {
					return err
				}
				continue
			}
			if !e.constantExpr(mod.Argument) {
				return fmt.Errorf("control count requires a constant expression")
			}
			v, err := e.expr(mod.Argument)
			if err != nil {
				return err
			}
			n, err := integer(v)
			if err != nil {
				return err
			}
			if n < 1 || n > int64(remaining) {
				return fmt.Errorf("invalid control count %d", n)
			}
			remaining -= int(n)
		}
		if remaining != len(op.Operands) {
			arity := -1
			switch op.Name {
			case "U":
				arity = 1
			case "gphase":
				arity = 0
			default:
				if sym, ok := e.env.get(op.Name); ok {
					if def, ok := sym.value.(*definition); ok && def.gate != nil {
						arity = len(def.gate.Qubits)
					}
				}
			}
			if arity >= 0 && remaining != arity {
				return fmt.Errorf("invalid control count for %q: got %d targets, want %d", op.Name, remaining, arity)
			}
		}
		return e.checkCasts(op.Duration)
	case *ir.GateDefinition:
		e.env.symbols[op.Name] = &binding{value: &definition{gate: op}}
		child := e.enclosed()
		for _, name := range op.Params {
			child.env.symbols[name] = &binding{}
		}

		for _, name := range op.Qubits {
			child.env.symbols[name] = &binding{}
		}

		return child.checkBlock(op.Body)
	case *ir.FunctionDefinition:
		e.env.symbols[op.Name] = &binding{value: &definition{
			function: op,
		}}

		child := e.enclosed()
		for _, param := range op.Params {
			if err := child.checkWidth(param.Type); err != nil {
				return err
			}

			child.env.symbols[param.Name] = &binding{
				typ: param.Type,
			}
		}

		if op.ReturnType != nil {
			if err := child.checkWidth(*op.ReturnType); err != nil {
				return err
			}
		}

		return child.checkBlock(op.Body)
	case *ir.Block:
		return e.enclosed().checkBlock(op.Body)
	case *ir.If:
		if err := e.checkCasts(op.Condition); err != nil {
			return err
		}
		if err := e.enclosed().checkBlock(op.Then); err != nil {
			return err
		}

		return e.enclosed().checkBlock(op.Else)
	case *ir.While:
		if err := e.checkCasts(op.Condition); err != nil {
			return err
		}
		return e.enclosed().checkBlock(op.Body)
	case *ir.For:
		if err := e.checkCasts(op.Iterable); err != nil {
			return err
		}
		if err := e.checkWidth(op.Type); err != nil {
			return err
		}

		child := e.enclosed()
		child.env.symbols[op.Variable] = &binding{
			typ: op.Type,
		}

		return child.checkBlock(op.Body)
	case *ir.Switch:
		if err := e.checkCasts(op.Value); err != nil {
			return err
		}
		if _, err := e.switchCases(op); err != nil {
			return err
		}

		if err := e.checkSubject(op.Value); err != nil {
			return err
		}

		for _, item := range op.Cases {
			if err := e.enclosed().checkBlock(item.Body); err != nil {
				return err
			}
		}
	}

	return nil
}

func (e *executor) checkSubject(expr ir.Expr) error {
	kind := e.subjectType(expr).Kind
	if kind != "" && kind != "int" && kind != "uint" {
		return fmt.Errorf("switch requires an integer")
	}
	return nil
}

// Infer the controlling type without executing the switch expression.
// An unknown result is checked by switchKey when execution reaches it.
func (e *executor) subjectType(expr ir.Expr) ir.Type {
	switch x := expr.(type) {
	case *ir.Literal:
		if x.Kind != "" {
			return ir.Type{Kind: x.Kind}
		}
		kind, _ := value.OperandType(x.Value)
		return ir.Type{Kind: kind}
	case *ir.Identifier:
		if sym, ok := e.env.get(x.Name); ok {
			if sym.typ.Kind != "" {
				return sym.typ
			}
			kind, _ := value.OperandType(sym.value)
			return ir.Type{Kind: kind}
		}
	case *ir.CastExpr:
		return x.Type
	case *ir.UnaryExpr:
		if x.Operator == "!" {
			return ir.Type{Kind: "bool"}
		}
		return e.subjectType(x.Value)
	case *ir.BinaryExpr:
		switch x.Operator {
		case "==", "!=", "<", "<=", ">", ">=", "&&", "||":
			return ir.Type{Kind: "bool"}
		case "<<", ">>":
			return e.subjectType(x.Left)
		}
		left, right := e.subjectType(x.Left), e.subjectType(x.Right)
		if x.Operator == "/" && left.Kind == "angle" && right.Kind == "angle" {
			return ir.Type{Kind: "uint"}
		}
		if left.Kind == "float" || right.Kind == "float" {
			return ir.Type{Kind: "float"}
		}
		if left.Kind == "angle" || right.Kind == "angle" {
			return ir.Type{Kind: "angle"}
		}
		if left.Kind == "bit" || right.Kind == "bit" {
			return ir.Type{Kind: "bit"}
		}
		if left.Kind == "bool" && right.Kind == "bool" {
			return left
		}
		if x.Operator == "**" && e.constantExpr(x.Right) {
			if v, err := e.expr(x.Right); err == nil {
				if n, err := integer(v); err == nil && n < 0 {
					return ir.Type{Kind: "float"}
				}
			}
		}
		return left
	case *ir.IndexExpr:
		// Each scalar subscript removes one axis. A range preserves it.
		var removed int64
		for {
			for _, idx := range x.Indices {
				if _, ranged := idx.(*ir.RangeExpr); !ranged {
					removed++
				}
			}
			parent, ok := x.Value.(*ir.IndexExpr)
			if !ok {
				break
			}
			x = parent
		}
		t := e.subjectType(x.Value)
		if t.Kind != "array" {
			return ir.Type{Kind: "bit"}
		}
		if t.Element == nil {
			return ir.Type{}
		}
		rank := int64(len(t.Dimensions))
		if t.Rank != nil {
			if !e.constantExpr(t.Rank) {
				return ir.Type{}
			}
			v, err := e.expr(t.Rank)
			if err != nil {
				return ir.Type{}
			}
			rank, err = integer(v)
			if err != nil {
				return ir.Type{}
			}
		}
		if removed == rank {
			return *t.Element
		}
		if removed > rank {
			return ir.Type{Kind: "bit"}
		}
		return t
	case *ir.CallExpr:
		if sym, ok := e.env.get(x.Name); ok {
			if def, ok := sym.value.(*definition); ok && def.function != nil {
				if def.function.ReturnType == nil {
					return ir.Type{Kind: "void"}
				}
				return *def.function.ReturnType
			}
		} else if x.Name == "mod" && len(x.Args) == 2 {
			return e.subjectType(&ir.BinaryExpr{Operator: "%", Left: x.Args[0], Right: x.Args[1]})
		} else {
			return ir.Type{Kind: "float"}
		}
	case *ir.MeasureExpr:
		return ir.Type{Kind: "bit"}
	case *ir.ArrayExpr, *ir.SetExpr:
		return ir.Type{Kind: "array"}
	}
	return ir.Type{}
}

// The nil key denotes default. A matching case can itself have an empty body.
func (e *executor) switchCases(op *ir.Switch) (map[any][]ir.Op, error) {
	cases := make(map[any][]ir.Op)
	hasLabel := false
	for _, item := range op.Cases {
		if item.Default {
			cases[nil] = item.Body
			continue
		}

		for _, expr := range item.Values {
			if !e.constantExpr(expr) {
				return nil, fmt.Errorf("switch case requires a constant expression")
			}

			val, err := e.expr(expr)
			if err != nil {
				return nil, err
			}

			label, err := switchKey(val)
			if err != nil {
				return nil, err
			}

			if _, ok := cases[label]; ok {
				return nil, fmt.Errorf("duplicate switch case %v", label)
			}

			cases[label] = item.Body
			hasLabel = true
		}
	}

	if !hasLabel {
		return nil, fmt.Errorf("switch requires at least one case")
	}

	return cases, nil
}

func (e *executor) run(ops []ir.Op) error {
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
	// A function computing a gate parameter must not contribute instructions
	// to the enclosing gate's unitary.
	if e.inGateFunction {
		switch op.(type) {
		case *ir.GateCall, *ir.Gate, *ir.Barrier, *ir.Nop:
			return fmt.Errorf("quantum operation in a function called from a gate")
		}
	}

	switch op := op.(type) {
	case *ir.Declaration:
		return e.declaration(op)
	case *ir.GateDefinition:
		return e.env.declare(op.Name, &binding{
			value: &definition{
				gate: op,
				env:  e.env.definitionScope(),
			},
			constant: true,
		})
	case *ir.FunctionDefinition:
		def := &definition{function: op}
		if err := e.env.declare(op.Name, &binding{
			value:    def,
			constant: true,
		}); err != nil {
			return err
		}

		// A function is visible in its own body for recursion.
		def.env = e.env.definitionScope()
		return nil
	case *ir.GateCall:
		return e.gateCall(op)
	case *ir.Gate:
		plan, err := e.resolvedGate(op, e.gateTargets)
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

		if err := uniqueQubits(qubits); err != nil {
			return err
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

		if err := uniqueQubits(qubits); err != nil {
			return err
		}

		e.state.result.Q.Reset(qubits...)
		return nil
	case *ir.Nop:
		for _, operand := range op.Operands {
			if _, err := e.quantum(operand); err != nil {
				return err
			}
		}

		return nil
	case *ir.Barrier:
		var qubits []q.Qubit
		for _, operand := range op.Operands {
			reg, err := e.quantum(operand)
			if err != nil {
				return err
			}

			qubits = append(qubits, reg.qubits...)
		}

		return uniqueQubits(qubits)
	case *ir.Alias:
		if e.env.outer == nil && e.state.result.Qubits[op.Name] != nil {
			return fmt.Errorf("alias %q conflicts with resolved qubit", op.Name)
		}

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
		if call, ok := op.Expression.(*ir.CallExpr); ok {
			_, err := e.call(call)
			return err
		}

		if _, err := e.expr(op.Expression); err != nil {
			return err
		}

		return nil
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
		subject, err := e.expr(op.Value)
		if err != nil {
			return err
		}

		key, err := switchKey(subject)
		if err != nil {
			return err
		}

		cases, err := e.switchCases(op)
		if err != nil {
			return err
		}

		body, matched := cases[key]
		if !matched {
			body = cases[nil]
		}

		return e.enclosed().run(body)
	case *ir.Return:
		var value any
		if op.Value != nil {
			v, err := e.destinationValue(op.Value, e.returnType)
			if err != nil {
				return err
			}

			value = v
		}

		return &returned{
			value: read(value),
		}
	case *ir.Break:
		return errBreak
	case *ir.Continue:
		return errContinue
	case *ir.End:
		if e.collect != nil {
			return fmt.Errorf("end in a gate")
		}

		return errEnd
	default:
		return fmt.Errorf("unsupported operation %T", op)
	}
}

func (e *executor) forLoop(op *ir.For) error {
	typ, err := e.resolveType(op.Type)
	if err != nil {
		return err
	}

	run := func(value any) error {
		if err := e.tick(); err != nil {
			return err
		}

		child := e.enclosed()
		value, err := child.cast(value, typ)
		if err != nil {
			return err
		}

		if typ.Kind == "bit" {
			value = classical(value, typ.Size != nil)
		}

		child.env.symbols[op.Variable] = &binding{
			value: value,
			typ:   typ,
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
	switch iterable := read(values).(type) {
	case []any:
		items = iterable
	case []bool:
		for _, bit := range iterable {
			items = append(items, value.Bit(bit))
		}
	case *array:
		// Read bit registers before the loop body can change their cells.
		for _, item := range iterable.items {
			items = append(items, read(item.value))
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

	return register{clbits: cells, array: true}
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

func (e *executor) expr(expr ir.Expr) (any, error) {
	switch expr := expr.(type) {
	case *ir.Literal:
		return value.Literal(expr.Kind, expr.Value)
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

		return value.Unary(expr.Operator, read(val))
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

		return value.Binary(expr.Operator, left, read(right))
	case *ir.IndexExpr:
		var view wordView
		item, err := e.reference(expr, &view, false)
		if err != nil {
			return nil, err
		}

		if view.word != nil {
			if err := view.refresh(); err != nil {
				return nil, err
			}

			return read(item.value), nil
		}

		return item.value, nil
	case *ir.ArrayExpr:
		return e.values(expr.Values)
	case *ir.SetExpr:
		return e.values(expr.Values)
	case *ir.ConcatExpr:
		qubits := make([]q.Qubit, 0)
		seen := make(map[q.Qubit]bool)
		for _, item := range expr.Values {
			reg, err := e.quantum(item)
			if err != nil {
				return nil, err
			}

			for _, id := range reg.qubits {
				if seen[id] {
					return nil, fmt.Errorf("duplicate qubit %d in register concatenation", id)
				}

				seen[id] = true
				qubits = append(qubits, id)
			}
		}

		return register{
			qubits: qubits,
			array:  true,
		}, nil
	case *ir.CallExpr:
		result, err := e.call(expr)
		if err != nil {
			return nil, err
		}

		if result == nil {
			return nil, fmt.Errorf("void function %q used as a value", expr.Name)
		}

		return result, nil
	case *ir.CastExpr:
		val, err := e.expr(expr.Value)
		if err != nil {
			return nil, err
		}

		typ, err := e.resolveType(expr.Type)
		if err != nil {
			return nil, err
		}

		return e.convert(val, typ, true)
	case *ir.MeasureExpr:
		if e.collect != nil {
			return nil, fmt.Errorf("measurement in a gate")
		}

		reg, err := e.quantum(expr.Operand)
		if err != nil {
			return nil, err
		}

		return e.measureRegister(reg)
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

		// Later expressions may mutate a previously evaluated array or slice.
		if a, ok := value.(*array); ok {
			values[i] = newCloner().array(a)
		} else {
			values[i] = read(value)
		}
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
	for i, item := range []ir.Expr{
		expr.Start,
		expr.Step,
		expr.Stop,
	} {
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

type indexKind int

const (
	registerIndex indexKind = iota
	arrayIndex
	wordIndex
)

func (e *executor) indices(expr ir.Expr, length int, kind indexKind) ([]int, bool, error) {
	// Negative range endpoints and array or word indices count from the end.
	normalize := func(n int64) int64 {
		if n < 0 {
			return n + int64(length)
		}
		return n
	}

	switch expr := expr.(type) {
	case *ir.RangeExpr:
		start, step, stop, err := e.rangeBounds(expr, length, true)
		if err != nil {
			return nil, false, err
		}

		// A step can skip the stop index, or the range can be empty.
		// Validate both explicit endpoints before iterating.
		if expr.Start != nil {
			start = normalize(start)
			if start < 0 || start >= int64(length) {
				return nil, false, fmt.Errorf("range start %d out of range [0:%d]", start, length)
			}
		}

		if expr.Stop != nil {
			stop = normalize(stop)
			if stop < 0 || stop >= int64(length) {
				return nil, false, fmt.Errorf("range stop %d out of range [0:%d]", stop, length)
			}
		}

		var indices []int
		for i := start; step > 0 && i <= stop || step < 0 && i >= stop; i += step {
			indices = append(indices, int(i))
			if step > 0 && i > math.MaxInt64-step || step < 0 && i < math.MinInt64-step {
				break
			}
		}

		return indices, true, nil
	case *ir.SetExpr:
		if kind == arrayIndex {
			return nil, false, fmt.Errorf("arrays do not support set indexing")
		}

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
				n = normalize(n)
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
			n = normalize(n)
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

		indices, multiple, err := e.indices(expr, size, arrayIndex)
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
	return e.convert(val, typ, false)
}

func (e *executor) convert(val any, typ ir.Type, explicit bool) (any, error) {
	if phase, ok := val.(*angle.Angle); ok {
		if phase == nil {
			return nil, fmt.Errorf("nil angle")
		}

		if typ.Kind == "angle" {
			// An input with the declared precision can pass through Cast unchanged.
			owned := *phase
			val = &owned
		}
	}

	if typ.Kind == "array" {
		if _, ok := val.(*array); !ok {
			val = read(val)
		}

		var values []any
		switch val := val.(type) {
		case nil:
		case []any:
			values = val
		case []bool:
			if !isBitArray(typ) {
				return nil, fmt.Errorf("expected array, got %T", val)
			}

			for _, bit := range val {
				values = append(values, bit)
			}
		case *array:
			if !explicit {
				if err := checkArrayType(typ, val.typ); err != nil {
					return nil, err
				}
			}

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

			value, err := e.convert(item, element, explicit)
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

	if _, ok := val.(*angle.Angle); ok && (typ.Kind == "int" || typ.Kind == "uint") {
		return nil, fmt.Errorf("cannot convert angle to %s", typ.Kind)
	}

	val = read(val)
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

	width := value.Unsized
	if typ.Size != nil {
		size, err := e.size(typ.Size)
		if err != nil {
			return nil, err
		}

		width = size
	}

	if _, ok := val.([]bool); ok && typ.Kind == "float" {
		return nil, fmt.Errorf("cannot convert bit register to float")
	}

	return value.CastOperand(val, typ.Kind, width)
}

func checkArrayType(dst, src ir.Type) error {
	if !reflect.DeepEqual(dst.Element, src.Element) {
		return fmt.Errorf("array element type or width mismatch")
	}

	if !reflect.DeepEqual(dst.Dimensions, src.Dimensions) {
		return fmt.Errorf("array assignment size mismatch")
	}

	return nil
}

// Normalize nonnegative labels so signed and unsigned values compare equally.
func switchKey(v any) (any, error) {
	switch n := value.Unwrap(read(v)).(type) {
	case int:
		return switchKey(int64(n))
	case int64:
		if n < 0 {
			return n, nil
		}
		return uint(n), nil
	case uint:
		return n, nil
	}
	return nil, fmt.Errorf("switch requires an integer")
}

func (e *executor) constantType(t ir.Type) bool {
	return e.constantExpr(t.Size, t.Rank) && e.constantExpr(t.Dimensions...) && (t.Element == nil || e.constantType(*t.Element))
}

func (e *executor) constantExpr(exprs ...ir.Expr) bool {
	for _, expr := range exprs {
		var ok bool
		switch x := expr.(type) {
		case nil, *ir.Literal:
			continue
		case *ir.Identifier:
			sym, found := e.env.get(x.Name)
			ok = found && sym.compileTime
		case *ir.UnaryExpr:
			ok = e.constantExpr(x.Value)
		case *ir.BinaryExpr:
			ok = e.constantExpr(x.Left, x.Right)
		case *ir.CastExpr:
			ok = e.constantType(x.Type) && e.constantExpr(x.Value)
		case *ir.IndexExpr:
			ok = e.constantExpr(x.Value) && e.constantExpr(x.Indices...)
		case *ir.RangeExpr:
			ok = e.constantExpr(x.Start, x.Step, x.Stop)
		case *ir.ArrayExpr:
			ok = e.constantExpr(x.Values...)
		case *ir.SetExpr:
			ok = e.constantExpr(x.Values...)
		case *ir.CallExpr:
			_, defined := e.env.get(x.Name)
			ok = !defined && e.constantExpr(x.Args...)
		}

		if !ok {
			return false
		}
	}

	return true
}

// Check the destination before measurement changes the state or consumes randomness.
func (e *executor) destinationValue(expr ir.Expr, typ ir.Type) (any, error) {
	m, ok := expr.(*ir.MeasureExpr)
	if !ok {
		return e.expr(expr)
	}

	if e.collect != nil {
		return nil, fmt.Errorf("measurement in a gate")
	}

	if typ.Kind != "bit" && !isBitArray(typ) {
		return nil, fmt.Errorf("measurement requires a bit destination")
	}

	reg, err := e.quantum(m.Operand)
	if err != nil {
		return nil, err
	}

	size := typ.Size
	if isBitArray(typ) {
		size = typ.Dimensions[0]
	}

	if reg.array != (size != nil) {
		return nil, fmt.Errorf("measurement size mismatch: expected scalar bit for a scalar qubit and bit register for a qubit register")
	}

	if size != nil {
		n, err := e.size(size)
		if err != nil {
			return nil, err
		}

		if n != len(reg.qubits) {
			return nil, fmt.Errorf("measurement size mismatch: got=%d, want=%d", len(reg.qubits), n)
		}
	}

	return e.measureRegister(reg)
}

func (e *executor) measureRegister(reg register) (any, error) {
	if err := uniqueQubits(reg.qubits); err != nil {
		return nil, err
	}

	bits := e.measure(reg.qubits)
	if !reg.array {
		return value.Bit(bits[0]), nil
	}

	return bits, nil
}

func (e *executor) declaration(op *ir.Declaration) error {
	if _, ok := e.env.symbols[op.Name]; ok {
		return fmt.Errorf("%q redeclared", op.Name)
	}

	if e.env.outer == nil {
		if op.Type.Kind == "qubit" && e.state.result.Qubits[op.Name] != nil {
			return fmt.Errorf("declaration %q conflicts with resolved qubit", op.Name)
		}

		if op.Type.Kind == "bit" && e.state.resolvedClbits[op.Name] != nil {
			return fmt.Errorf("declaration %q conflicts with resolved clbit", op.Name)
		}
	}

	if op.Constant && (!e.constantExpr(op.Value) || !e.constantType(op.Type)) {
		return fmt.Errorf("const %q requires a constant expression", op.Name)
	}

	if op.Type.Kind == "qubit" && !e.constantExpr(op.Type.Size) {
		return fmt.Errorf("qubit size requires a constant expression")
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

		if err := e.env.declare(op.Name, &binding{
			value: register{
				qubits: qubits,
				array:  typ.Size != nil,
			},
			typ:      typ,
			constant: true,
		}); err != nil {
			return err
		}

		if e.env.outer == nil {
			e.state.result.QubitOrder = append(e.state.result.QubitOrder, op.Name)
		}

		return nil
	}

	var val any
	if op.Input {
		input, ok := e.state.inputs[op.Name]
		if !ok || input == nil {
			return fmt.Errorf("missing input %q", op.Name)
		}

		val = input
	} else if op.Value != nil {
		val, err = e.destinationValue(op.Value, typ)
		if err != nil {
			return err
		}
	}

	converted, err := e.cast(val, typ)
	if err != nil {
		return err
	}

	if typ.Kind == "bit" {
		converted = classical(converted, typ.Size != nil)
	}

	return e.env.declare(op.Name, &binding{
		value:       converted,
		typ:         typ,
		constant:    op.Constant || op.Input,
		compileTime: op.Constant,
	})
}

// Indexed reads and writes to a fixed-width value use a temporary register. Nested indices select
// cells in the same register, so each index expression is evaluated once.
type wordView struct {
	single bool
	word   *binding
	bits   register
}

// Populate the selected cells only after all index expressions have run.
// They may mutate the underlying word via a mutable array argument.
func (dst *wordView) refresh() error {
	current, err := value.Cast(dst.word.value, "bit", len(dst.bits.clbits))
	if err != nil {
		return err
	}

	for i, bit := range current.([]bool) {
		*dst.bits.clbits[i] = bit
	}

	return nil
}

func (e *executor) reference(expr ir.Expr, dst *wordView, write bool) (*binding, error) {
	switch expr := expr.(type) {
	case *ir.Identifier:
		sym, ok := e.env.get(expr.Name)
		if !ok {
			if write {
				return nil, fmt.Errorf("undefined assignment target %q", expr.Name)
			}

			return nil, fmt.Errorf("undefined identifier %q", expr.Name)
		}

		if write && sym.constant {
			return nil, fmt.Errorf("cannot assign to constant %q", expr.Name)
		}

		return sym, nil
	case *ir.IndexExpr:
		sym, err := e.reference(expr.Value, dst, write)
		if err != nil {
			return nil, err
		}

		if kind, width := value.OperandType(sym.value); (kind == "uint" || kind == "int" || kind == "angle") && width > 0 {
			dst.word = sym
			dst.bits = classical(make([]bool, width), true)
			item, err := e.index(dst.bits, wordIndex, expr.Indices...)
			if err != nil {
				return nil, err
			}
			// A single bit slice is still a register of width one.
			reg := item.value.(register)
			dst.single = !reg.array
			reg.array = true
			item.value = reg
			return item, nil
		}

		if dst.word != nil {
			dst.single = false
			return e.index(sym.value, wordIndex, expr.Indices...)
		}

		return e.index(sym.value, registerIndex, expr.Indices...)
	default:
		if write {
			return nil, fmt.Errorf("invalid assignment target %T", expr)
		}

		val, err := e.expr(expr)
		if err != nil {
			return nil, err
		}

		return &binding{value: val}, nil
	}
}

func (e *executor) assignment(op *ir.Assignment) error {
	var dst wordView
	target, err := e.reference(op.Target, &dst, true)
	if err != nil {
		return err
	}

	a, ok := target.value.(*array)
	bitArray := ok && isBitArray(a.typ)
	if bitArray {
		target = &binding{value: a.bitRegister()}
	}

	typ := target.typ
	reg, isBit := target.value.(register)
	if dst.single {
		// A single indexed destination also accepts scalar measurements.
		reg.array = false
		target.value = reg
	}
	if isBit {
		typ = reg.bitType()
	}

	if len(reg.clbits) > 1 {
		seen := make(map[*bool]int, len(reg.clbits))
		for i, bit := range reg.clbits {
			if first, ok := seen[bit]; ok {
				if _, measuring := op.Value.(*ir.MeasureExpr); measuring {
					return fmt.Errorf("duplicate measurement target at positions %d and %d", first, i)
				}

				return fmt.Errorf("duplicate assignment target at positions %d and %d", first, i)
			}

			seen[bit] = i
		}
	}

	var left any
	if op.Operator != "=" {
		if dst.word != nil {
			if err := dst.refresh(); err != nil {
				return err
			}
		}

		left = read(target.value)
	}

	if _, measuring := op.Value.(*ir.MeasureExpr); measuring {
		switch op.Operator {
		case "=", "&=", "|=", "^=":
		default:
			return fmt.Errorf("unsupported measurement assignment %s", op.Operator)
		}
	}
	val, err := e.destinationValue(op.Value, typ)
	if err != nil {
		return err
	}

	if op.Operator != "=" {
		updated, err := value.Binary(strings.TrimSuffix(op.Operator, "="), left, read(val))
		if err != nil {
			return err
		}

		val = updated
	}

	if bitArray {
		val = read(val)
		if _, ok := val.([]bool); !ok {
			return fmt.Errorf("expected array, got %T", val)
		}
	}

	if dst.word == nil {
		return e.store(target, val)
	}

	// Preserve updates to unselected bits made while evaluating the RHS.
	if err := dst.refresh(); err != nil {
		return err
	}

	if err := e.store(target, val); err != nil {
		return err
	}

	return e.store(dst.word, dst.bits)
}

func (e *executor) store(target *binding, val any) error {
	if reg, ok := target.value.(register); ok {
		if reg.qubits != nil {
			return fmt.Errorf("cannot assign a quantum register")
		}

		converted, err := e.cast(val, reg.bitType())
		if err != nil {
			return err
		}

		bits, ok := converted.([]bool)
		if !ok {
			bits = []bool{value.Unwrap(converted).(bool)}
		}

		for i, bit := range bits {
			*reg.clbits[i] = bit
		}

		return nil
	}

	if dst, ok := target.value.(*array); ok {
		var src []any
		switch val := val.(type) {
		case *array:
			if err := checkArrayType(dst.typ, val.typ); err != nil {
				return err
			}

			for _, item := range val.items {
				src = append(src, item.value)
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
			if def.function.Params[i].Type.Kind == "array" {
				if reg, ok := val.(register); ok && reg.qubits == nil && reg.array {
					val = reg.bitArray()
				}

				args[i] = val
			} else {
				args[i] = read(val)
			}
		}

		child := *e
		child.env = newScope(def.env)
		child.inGateFunction = e.collect != nil
		child.calls++
		seen := make(map[q.Qubit]bool)
		mutable := make(map[any]bool)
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

				if !typ.ReadOnly && !arr.claim(mutable) {
					return nil, fmt.Errorf("overlapping mutable array argument %q", param.Name)
				}

				val = arr
			} else {
				converted, err := child.cast(args[i], typ)
				if err != nil {
					return nil, err
				}

				val = converted
				if typ.Kind == "qubit" {
					for _, id := range converted.(register).qubits {
						if seen[id] {
							return nil, fmt.Errorf("duplicate qubit %d in call to %q", id, expr.Name)
						}
						seen[id] = true
					}
				}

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

		// Resolve the signature before local declarations can shadow its constants.
		child.returnType = ir.Type{}
		if def.function.ReturnType != nil {
			var err error
			child.returnType, err = child.resolveType(*def.function.ReturnType)
			if err != nil {
				return nil, err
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

			return child.cast(ret.value, child.returnType)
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

	for _, arg := range args {
		switch read(arg).(type) {
		case value.Bit, []bool:
			return nil, fmt.Errorf("bit register is not a numeric argument")
		}
	}

	return value.Builtin(expr.Name, args...)
}

// Array views share leaf bindings. Register views wrap the same bits
// in new bindings, so compare their underlying cells instead.
func (a *array) claim(seen map[any]bool) bool {
	for _, item := range a.items {
		switch v := item.value.(type) {
		case *array:
			if !v.claim(seen) {
				return false
			}
		case register:
			for _, bit := range v.clbits {
				if seen[bit] {
					return false
				}

				seen[bit] = true
			}
		default:
			if seen[item] {
				return false
			}

			seen[item] = true
		}
	}

	return true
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

	return plan.apply(e.state.result.Q, nil, e.tick)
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
	child.gateTargets = targets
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
			switch operation.(type) {
			case *ir.Barrier, *ir.Nop:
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
	qsim := q.New()

	for col := range dim {
		amplitude := make([]complex128, dim)
		amplitude[col] = 1

		qsim.Qubit().Set(vector.New(amplitude...))
		if err := local.apply(qsim, nil, e.tick); err != nil {
			return nil, err
		}

		for row, value := range qsim.Amplitude() {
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
