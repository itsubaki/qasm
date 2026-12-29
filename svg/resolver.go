package svg

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/itsubaki/qasm/constant"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/value"
)

type register struct {
	qubits []ir.Qubit
	clbits []ir.Clbit
	array  bool
}

func (r register) size() int {
	return len(r.qubits) + len(r.clbits)
}

type functionInfo struct {
	*ir.FunctionDefinition
	values    map[string]any
	registers map[string]register
}

type gateInfo struct {
	parameters int
	arity      int
	controls   int
	target     string
	swap       bool
}

// Block scopes share mutable values and the wires allocated on first measurement.
type variable struct {
	readOnly bool
	value    any
	wires    map[int]ir.Clbit
}

type resolver struct {
	names     map[string]bool
	keepCase  map[string]bool
	display   map[*ir.Gate]gateDisplay
	qubits    []ir.Wire
	clbits    []ir.Wire
	ops       []ir.Op
	phases    []string
	registers map[string]register
	values    map[string]any
	functions map[string]functionInfo
	gates     map[string]gateInfo
	hardware  map[int64]ir.Qubit
	calls     int
	ended     bool
}

func newResolver(circuit *ir.Circuit) *resolver {
	return &resolver{
		names:     make(map[string]bool),
		keepCase:  make(map[string]bool),
		display:   make(map[*ir.Gate]gateDisplay),
		qubits:    slices.Clone(circuit.Qubits),
		clbits:    slices.Clone(circuit.Clbits),
		registers: make(map[string]register),
		functions: make(map[string]functionInfo),
		hardware:  make(map[int64]ir.Qubit),
		values: map[string]any{
			"pi":    math.Pi,
			"π":     math.Pi,
			"tau":   2 * math.Pi,
			"τ":     2 * math.Pi,
			"euler": math.E,
			"ℇ":     math.E,
		},
		gates: map[string]gateInfo{
			"U":      {arity: 1, parameters: 3},
			"gphase": {arity: 0, parameters: 1},
		},
	}
}

func (r *resolver) resolve(ops []ir.Op) error {
	for i, op := range ops {
		if r.ended {
			break
		}

		if err := r.operation(op); err != nil {
			return fmt.Errorf("operation[%d]: %w", i, err)
		}
	}

	return nil
}

func (r *resolver) operation(op ir.Op) error {
	switch op := op.(type) {
	case *ir.Declaration:
		return r.declaration(op)
	case *ir.GateDefinition:
		r.names[op.Name] = true
		if (op.Name == "p" || op.Name == "x") && !isPhasePrimitive(op) {
			r.keepCase[strings.ToUpper(op.Name)] = true
		}

		info := r.gateInfo(op)
		info.parameters = len(op.Params)
		r.gates[op.Name] = info
		return nil
	case *ir.FunctionDefinition:
		if err := r.checkSignature(op); err != nil {
			return err
		}
		r.names[op.Name] = true
		r.functions[op.Name] = functionInfo{
			FunctionDefinition: op,
			values:             r.values,
			registers:          r.registers,
		}

		return nil
	case *ir.GateCall:
		r.names[op.Name] = true
		return r.gateCall(op)
	case *ir.Gate:
		r.names[op.Name] = true
		if err := checkResolvedGate(op); err != nil {
			return err
		}
		return r.gate(op, nil)
	case *ir.Measurement:
		return r.measurement(op.Qubits, op.Clbits)
	case *ir.Reset:
		// Resets are omitted from the diagram, as in the original renderer.
		if op.Operand != nil {
			reg, err := r.quantum(op.Operand)
			if err != nil {
				return err
			}
			return uniqueQubits(reg.qubits)
		}

		return nil
	case *ir.Nop:
		for _, operand := range op.Operands {
			if _, err := r.quantum(operand); err != nil {
				return err
			}
		}

		return nil
	case *ir.Barrier:
		qubits := slices.Clone(op.Qubits)
		for _, operand := range op.Operands {
			reg, err := r.quantum(operand)
			if err != nil {
				return err
			}

			qubits = append(qubits, reg.qubits...)
		}

		if len(op.Operands) == 0 && len(op.Qubits) == 0 {
			for i := range r.qubits {
				qubits = append(qubits, ir.Qubit(i))
			}
		}

		if len(qubits) > 0 {
			if err := uniqueQubits(qubits); err != nil {
				return err
			}
			r.ops = append(r.ops, &ir.Barrier{
				Qubits: qubits})
		}

		return nil
	case *ir.Alias:
		reg, err := r.quantum(op.Value)
		if err != nil {
			return err
		}

		delete(r.values, op.Name)
		r.registers[op.Name] = reg
		return nil
	case *ir.Assignment:
		if measure, ok := op.Value.(*ir.MeasureExpr); ok {
			if op.Operator != "=" {
				return fmt.Errorf("measurement requires plain assignment")
			}

			return r.measure(measure, op.Target)
		}

		return fmt.Errorf("classical assignments are unsupported in SVG")
	case *ir.ExpressionStatement:
		switch expr := op.Expression.(type) {
		case *ir.MeasureExpr:
			return r.measure(expr, nil)
		case *ir.CallExpr:
			_, err := r.call(expr, false)
			return err
		default:
			return fmt.Errorf("unsupported SVG expression %T", expr)
		}
	case *ir.Block:
		registers, values, functions, gates := r.registers, r.values, r.functions, r.gates
		defer func() {
			r.registers, r.values, r.functions, r.gates = registers, values, functions, gates
		}()

		r.registers = maps.Clone(r.registers)
		r.values = maps.Clone(r.values)
		r.functions = maps.Clone(r.functions)
		r.gates = maps.Clone(r.gates)
		return r.resolve(op.Body)
	case *ir.End:
		r.ended = true
		return nil
	default:
		return fmt.Errorf("unsupported SVG operation %T", op)
	}
}

func (r *resolver) lookupConstant(name string) (bool, bool) {
	v, ok := r.values[name]
	_, mutable := v.(*variable)
	_, function := r.functions[name]
	_, register := r.registers[name]
	return ok && !mutable, ok || function || register
}

func (r *resolver) checkSignature(fn *ir.FunctionDefinition) error {
	params := make(map[string]bool)
	var lookup constant.Lookup = func(name string) (bool, bool) {
		if params[name] || name == fn.Name {
			return false, true
		}

		return r.lookupConstant(name)
	}

	for _, p := range fn.Params {
		if err := lookup.CheckWidth(p.Type, r.arraySize); err != nil {
			return err
		}

		params[p.Name] = true
	}

	if fn.ReturnType != nil {
		return lookup.CheckWidth(*fn.ReturnType, r.arraySize)
	}

	return nil
}

func (r *resolver) declaration(op *ir.Declaration) error {
	lookup := constant.Lookup(r.lookupConstant)
	if op.Constant && (!lookup.Expr(op.Value) || !lookup.Type(op.Type)) {
		return fmt.Errorf("const %q requires a constant expression", op.Name)
	}

	if op.Type.Kind == "qubit" && !lookup.Expr(op.Type.Size) {
		return fmt.Errorf("qubit size requires a constant expression")
	}

	if err := lookup.CheckWidth(op.Type, nil); err != nil {
		return err
	}

	measure, measuring := op.Value.(*ir.MeasureExpr)
	if measuring && op.Type.Kind == "array" && len(op.Type.Dimensions) == 1 &&
		op.Type.Element.Kind == "bit" && op.Type.Element.Size == nil {
		decl := *op
		decl.Value = nil
		a, err := r.arrayDeclaration(&decl)
		if err != nil {
			return err
		}

		reg, err := r.quantum(measure.Operand)
		if err != nil {
			return err
		}

		delete(r.registers, op.Name)
		r.values[op.Name] = &variable{
			value: a,
		}

		bits, err := r.measureTarget(&ir.Identifier{
			Name: op.Name,
		})
		if err != nil {
			return err
		}

		return r.measureInto(reg, bits)
	}

	if measuring && op.Type.Kind != "bit" {
		return fmt.Errorf("measurement target must be a bit register")
	}

	typ := op.Type
	size := int64(1)
	if (typ.Kind == "qubit" || typ.Kind == "bit") && typ.Size != nil {
		n, err := r.integer(typ.Size)
		if err != nil {
			return err
		}

		if n < 1 || n > int64(math.MaxInt) {
			return fmt.Errorf("invalid register size %d", n)
		}

		size = n
		typ.Size = &ir.Literal{
			Value: size,
		}
	}

	var initial any
	var measured register
	var err error
	if typ.Kind == "array" {
		initial, err = r.arrayDeclaration(op)
	} else if measuring {
		measured, err = r.quantum(measure.Operand)
	} else if op.Value != nil && !op.Input {
		initial, err = r.eval(op.Value)
	}

	if err != nil {
		return err
	}

	switch typ.Kind {
	case "int", "uint", "float", "angle", "bool", "bit":
		v, err := r.cast(initial, typ)
		if err != nil {
			return err
		}

		initial = v
	}

	if typ.Kind != "qubit" && typ.Kind != "bit" {
		delete(r.registers, op.Name)
		if !op.Constant {
			initial = &variable{
				value:    initial,
				readOnly: op.Input,
			}
		}

		r.values[op.Name] = initial
		return nil
	}

	delete(r.values, op.Name)
	if op.Type.Kind == "bit" {
		if op.Constant {
			r.values[op.Name] = initial
		} else {
			width := value.Unsized
			if typ.Size != nil {
				width = int(size)
			}

			r.values[op.Name] = &variable{
				value: runtimeValue{
					kind:  "bit",
					width: width,
				},
				readOnly: op.Input,
			}
		}
	}

	var qubits []ir.Qubit
	var clbits []ir.Clbit
	for i := range int(size) {
		var index *int
		if op.Type.Size != nil {
			index = &i
		}

		if op.Type.Kind == "qubit" {
			qubits = append(qubits, ir.Qubit(len(r.qubits)))
			r.qubits = append(r.qubits, ir.Wire{
				Name:  op.Name,
				Index: index,
			})

			continue
		}

		clbits = append(clbits, ir.Clbit(len(r.clbits)))
		r.clbits = append(r.clbits, ir.Wire{
			Name:  op.Name,
			Index: index,
		})
	}

	r.registers[op.Name] = register{
		qubits: qubits,
		clbits: clbits,
		array:  op.Type.Size != nil,
	}

	if measuring {
		return r.measureInto(measured, r.registers[op.Name])
	}

	return nil
}

func (r *resolver) operand(expr ir.Expr) (register, error) {
	switch expr := expr.(type) {
	case *ir.Identifier:
		if reg, ok := r.registers[expr.Name]; ok {
			return reg, nil
		}

		return register{}, fmt.Errorf("undefined register %q", expr.Name)
	case *ir.HardwareQubit:
		id, ok := r.hardware[expr.Index]
		if !ok {
			id = ir.Qubit(len(r.qubits))
			r.hardware[expr.Index] = id
			r.qubits = append(r.qubits, ir.Wire{
				Name: fmt.Sprintf("$%d", expr.Index),
			})
		}

		return register{
			qubits: []ir.Qubit{id},
		}, nil
	case *ir.IndexExpr:
		reg, err := r.operand(expr.Value)
		if err != nil {
			return register{}, err
		}

		if !reg.array || len(expr.Indices) != 1 {
			return register{}, fmt.Errorf("expected one register index")
		}

		indices, array, err := r.indices(expr.Indices[0], reg.size(), false)
		if err != nil {
			return register{}, err
		}

		var qubits []ir.Qubit
		var clbits []ir.Clbit
		for _, i := range indices {
			if reg.qubits != nil {
				qubits = append(qubits, reg.qubits[i])
				continue
			}

			clbits = append(clbits, reg.clbits[i])
		}

		return register{
			qubits: qubits,
			clbits: clbits,
			array:  array,
		}, nil
	case *ir.ConcatExpr:
		var qubits []ir.Qubit
		seen := make(map[ir.Qubit]bool)
		for _, expr := range expr.Values {
			part, err := r.quantum(expr)
			if err != nil {
				return register{}, err
			}

			for _, id := range part.qubits {
				if seen[id] {
					return register{}, fmt.Errorf("duplicate qubit %d in register concatenation", id)
				}

				seen[id] = true
				qubits = append(qubits, id)
			}
		}

		return register{
			qubits: qubits,
			array:  true,
		}, nil
	default:
		return register{}, fmt.Errorf("unsupported SVG operand %T", expr)
	}
}

func (r *resolver) quantum(expr ir.Expr) (register, error) {
	reg, err := r.operand(expr)
	if err != nil {
		return register{}, err
	}

	if len(reg.qubits) == 0 {
		return register{}, fmt.Errorf("expected a nonempty quantum operand")
	}

	return reg, nil
}

func (r *resolver) indices(expr ir.Expr, size int, unsigned bool) ([]int64, bool, error) {
	indices, multiple, err := r.indexSet(expr, size)
	if err != nil {
		return nil, false, err
	}

	if len(indices) == 0 {
		return nil, false, fmt.Errorf("empty index set")
	}

	_, isRange := expr.(*ir.RangeExpr)
	for j, i := range indices {
		if unsigned && !isRange && i < 0 {
			i += int64(size)
			indices[j] = i
		}

		if i < 0 || i >= int64(size) {
			return nil, false, fmt.Errorf("register index %d out of range for size %d", i, size)
		}
	}

	return indices, multiple, nil
}

func (r *resolver) indexSet(expr ir.Expr, size int) ([]int64, bool, error) {
	switch expr := expr.(type) {
	case *ir.SetExpr:
		var indices []int64
		for _, expr := range expr.Values {
			index, err := r.integer(expr)
			if err != nil {
				return nil, false, err
			}

			indices = append(indices, index)
		}

		return indices, true, nil
	case *ir.RangeExpr:
		span, err := r.indexRange(expr, size)
		if err != nil {
			return nil, false, fmt.Errorf("invalid register range: %w", err)
		}

		if span.count < 0 {
			return nil, false, fmt.Errorf("register range bounds must be static numbers")
		}

		indices := make([]int64, span.count)
		for i := range indices {
			indices[i] = span.start + int64(i)*span.step
		}

		return indices, true, nil
	default:
		index, err := r.integer(expr)
		return []int64{index}, false, err
	}
}

// Standard controlled gates use the leading operands as controls.
// Keep all four CU parameters visible, including the conditional phase.
func standardGate(name string) gateInfo {
	switch strings.ToLower(name) {
	case "cx", "cy", "cz", "ch", "cp", "cphase", "crx", "cry", "crz":
		return gateInfo{
			arity:    2,
			controls: 1,
			target:   strings.ToUpper(name[1:]),
		}
	case "cu":
		return gateInfo{
			arity:    2,
			controls: 1,
			target:   "CU",
		}
	case "ccx":
		return gateInfo{
			arity:    3,
			controls: 2,
			target:   "X",
		}
	case "cswap":
		return gateInfo{
			arity:    3,
			controls: 1,
			target:   "SWAP",
		}
	}

	return gateInfo{}
}

// Only the standard definitions of p and x may share the labels of
// the operations generated by a controlled global phase.
func isPhasePrimitive(def *ir.GateDefinition) bool {
	if len(def.Qubits) != 1 || len(def.Body) == 0 {
		return false
	}

	u, ok := def.Body[0].(*ir.GateCall)
	if !ok || u.Name != "U" || len(u.Modifiers) != 0 || len(u.Operands) != 1 {
		return false
	}

	if id, ok := u.Operands[0].(*ir.Identifier); !ok || id.Name != def.Qubits[0] {
		return false
	}

	if def.Name == "p" {
		return len(def.Body) == 1 && len(def.Params) == 1 && expressionList(u.Params) == "0,0,"+def.Params[0]
	}

	if len(def.Body) != 2 || len(def.Params) != 0 || expressionList(u.Params) != "pi,0,pi" {
		return false
	}

	phase, ok := def.Body[1].(*ir.GateCall)
	return ok && phase.Name == "gphase" && len(phase.Modifiers) == 0 && len(phase.Operands) == 0 && expressionList(phase.Params) == "-pi/2"
}

// Check the definition as well as the name: a user-defined gate may use
// the same name without having the standard gate's control semantics.
func (r *resolver) gateInfo(def *ir.GateDefinition) gateInfo {
	plain := gateInfo{
		arity: len(def.Qubits),
	}

	if def.Name == "swap" && plain.arity == 2 && len(def.Params) == 0 && len(def.Body) == 3 {
		for i, op := range def.Body {
			call, ok := op.(*ir.GateCall)
			if !ok || r.gates[call.Name] != standardGate("cx") || len(call.Operands) != 2 ||
				len(call.Modifiers) != 0 || len(call.Params) != 0 {
				return plain
			}

			for j, operand := range call.Operands {
				if id, ok := operand.(*ir.Identifier); !ok || id.Name != def.Qubits[(i+j)%2] {
					return plain
				}
			}
		}

		return gateInfo{
			arity: 2,
			swap:  true,
		}
	}

	info := standardGate(def.Name)
	if info.controls == 0 || info.arity != plain.arity {
		return plain
	}

	body, params := def.Body, def.Params
	if info.target == "CU" && len(body) == 2 {
		if len(params) != 4 || r.keepCase["P"] {
			return plain
		}

		phase, ok := body[0].(*ir.GateCall)
		if !ok || phase.Name != "p" || len(phase.Operands) != 1 || len(phase.Modifiers) != 0 ||
			len(phase.Params) != 1 {
			return plain
		}

		if id, ok := phase.Params[0].(*ir.Identifier); !ok || id.Name != params[3] {
			return plain
		}

		if id, ok := phase.Operands[0].(*ir.Identifier); !ok || id.Name != def.Qubits[0] {
			return plain
		}

		body, params = body[1:], params[:3]
	}

	if len(body) != 1 {
		return plain
	}

	call, ok := body[0].(*ir.GateCall)
	if !ok || len(call.Operands) != plain.arity || len(call.Params) != len(params) {
		return plain
	}

	for i, operand := range call.Operands {
		if id, ok := operand.(*ir.Identifier); !ok || id.Name != def.Qubits[i] {
			return plain
		}
	}

	for i, param := range call.Params {
		if id, ok := param.(*ir.Identifier); !ok || id.Name != params[i] {
			return plain
		}
	}

	info.parameters = len(def.Params)
	target := strings.ToLower(info.target)
	if info.target == "SWAP" {
		info.swap = r.gates[target].swap
	}

	if len(def.Body) == 1 && len(call.Modifiers) == 0 && r.gates[call.Name] == info {
		return info
	}

	if info.target == "CU" {
		if len(def.Body) != 2 {
			return plain
		}

		target = "U"
	}

	if call.Name != target || len(call.Modifiers) != 1 || call.Modifiers[0].Kind != ir.Ctrl {
		return plain
	}

	count, ok := call.Modifiers[0].Argument.(*ir.Literal)
	if !ok || count.Value != int64(info.controls) {
		return plain
	}

	return info
}

func (r *resolver) gateCall(op *ir.GateCall) error {
	if op.Duration != nil {
		return fmt.Errorf("gate durations are unsupported in SVG")
	}

	for _, param := range op.Params {
		if _, err := r.numericArgument(param); err != nil {
			return err
		}
	}

	var modifiers []ir.Modifier
	var controlCount int
	for _, modifier := range op.Modifiers {
		mod := ir.Modifier{
			Kind: modifier.Kind,
		}

		switch modifier.Kind {
		case ir.Ctrl, ir.NegCtrl:
			if !constant.Lookup(r.lookupConstant).Expr(modifier.Argument) {
				return fmt.Errorf("control count requires a constant expression")
			}

			count, err := r.integer(modifier.Argument)
			if err != nil {
				return err
			}

			if count < 1 || count > int64(len(op.Operands)) {
				return fmt.Errorf("invalid control count %d", count)
			}

			mod.Count = int(count)
			controlCount += mod.Count
		case ir.Pow:
			power, err := r.number(modifier.Argument)
			if err != nil {
				return err
			}

			if runtimeOperand(power).kind == "bit" {
				return fmt.Errorf("bit register is not a numeric argument")
			}

			mod.Power, err = value.Number(power)
			if err != nil {
				return err
			}
		}

		modifiers = append(modifiers, mod)
	}

	var operands []register
	var arraySize int
	size := 1

	for _, operand := range op.Operands {
		reg, err := r.quantum(operand)
		if err != nil {
			return err
		}

		if reg.array {
			if arraySize != 0 && arraySize != reg.size() {
				return fmt.Errorf("gate operand size mismatch: %d and %d", arraySize, reg.size())
			}

			arraySize, size = reg.size(), reg.size()
		}

		operands = append(operands, reg)
	}

	info, ok := r.gates[op.Name]
	if !ok {
		return fmt.Errorf("undefined gate %q", op.Name)
	}

	if len(op.Params) != info.parameters {
		return fmt.Errorf("%s expects %d parameters, got %d", op.Name, info.parameters, len(op.Params))
	}

	if len(operands) != info.arity+controlCount {
		return fmt.Errorf("%s expects %d operands, got %d", op.Name, info.arity+controlCount, len(operands))
	}

	name := op.Name
	if info.controls > 0 {
		name = info.target
		modifiers = append(modifiers, ir.Modifier{
			Kind:  ir.Ctrl,
			Count: info.controls,
		})
	}

	for i := range size {
		gate := &ir.Gate{
			Name:      name,
			Modifiers: modifiers,
		}

		for _, operand := range operands {
			var index int
			if operand.array {
				index = i
			}

			gate.Qubits = append(gate.Qubits, operand.qubits[index])
		}

		if err := r.gate(gate, op); err != nil {
			return err
		}
	}

	return nil
}

func checkResolvedGate(op *ir.Gate) error {
	if op.Body != nil {
		for _, child := range op.Body {
			if gate, ok := child.(*ir.Gate); ok {
				if err := checkResolvedGate(gate); err != nil {
					return err
				}
			}
		}
		return nil
	}

	params, targets, known := ir.PrimitiveArity(op.Name)
	if !known {
		return nil
	}
	if len(op.Params) != params {
		return fmt.Errorf("%s expects %d parameters, got %d", op.Name, params, len(op.Params))
	}
	operands, err := op.Targets()
	if err != nil {
		return err
	}
	if len(operands) != targets {
		return fmt.Errorf("%s expects %d operands, got %d", op.Name, targets, len(operands))
	}
	return nil
}

func (r *resolver) gate(op *ir.Gate, source *ir.GateCall) error {
	var display gateDisplay
	if info := standardGate(op.Name); source == nil && op.Body == nil && info.controls > 0 {
		display.standardTarget = true
		targets, err := op.Targets()
		if err != nil {
			return err
		}

		if len(targets) != info.arity {
			return fmt.Errorf("%s expects %d operands, got %d", op.Name, info.arity, len(targets))
		}

		gate := *op
		gate.Name = info.target
		gate.Modifiers = append(slices.Clone(op.Modifiers), ir.Modifier{
			Kind:  ir.Ctrl,
			Count: info.controls,
		})

		op = &gate
	}

	controls, err := op.Controls()
	if err != nil {
		return err
	}

	if err := uniqueQubits(op.Qubits); err != nil {
		return err
	}

	if op.Name != "gphase" || op.Body != nil {
		if source != nil {
			info := r.gates[source.Name]
			display.standardTarget = info.controls > 0
			display.swap = info.swap
			display.params = expressionList(source.Params)
		} else {
			display.swap = op.Body == nil && strings.EqualFold(op.Name, "swap")
		}

		if display.standardTarget || display.swap || display.params != "" {
			r.display[op] = display
		}

		r.ops = append(r.ops, op)
		return nil
	}

	if len(op.Qubits) != len(controls) {
		return fmt.Errorf("gphase control operand mismatch")
	}

	if len(controls) == 0 {
		var phase string
		if source != nil {
			phase = phaseText(source)
		} else {
			params := make([]string, len(op.Params))
			for i, value := range op.Params {
				params[i] = fmt.Sprint(value)
			}

			phase = gateName(op, op.Name) + "(" + strings.Join(params, ",") + ")"
		}

		r.phases = append(r.phases, phase)
		return nil
	}

	// A controlled global phase is P on the last control. A negative last
	// control is represented by X P X, preserving the remaining controls.
	gate := *op
	gate.Name = "P"
	display.phaseTarget = true
	if source != nil {
		display.params = expressionList(source.Params)
	}
	r.display[&gate] = display

	gate.Modifiers = slices.Clone(op.Modifiers)
	for i := len(gate.Modifiers) - 1; i >= 0; i-- {
		mod := &gate.Modifiers[i]
		if mod.Kind != ir.Ctrl && mod.Kind != ir.NegCtrl {
			continue
		}

		mod.Count--
		if mod.Count == 0 {
			gate.Modifiers = slices.Delete(gate.Modifiers, i, i+1)
		}

		break
	}

	target := []ir.Qubit{controls[len(controls)-1].Qubit}
	negative := controls[len(controls)-1].Negative

	flip := func() {
		x := &ir.Gate{
			Name:   "X",
			Qubits: target,
		}

		r.display[x] = gateDisplay{
			phaseTarget: true,
		}

		r.ops = append(r.ops, x)
	}

	if negative {
		flip()
	}

	r.ops = append(r.ops, &gate)
	if negative {
		flip()
	}

	return nil
}

func uniqueQubits(qubits []ir.Qubit) error {
	seen := make(map[ir.Qubit]bool)
	for _, qubit := range qubits {
		if seen[qubit] {
			return fmt.Errorf("duplicate qubit %d", qubit)
		}

		seen[qubit] = true
	}

	return nil
}

func (r *resolver) measurement(qubits []ir.Qubit, clbits []ir.Clbit) error {
	if err := uniqueQubits(qubits); err != nil {
		return err
	}
	if len(clbits) > 0 && len(qubits) != len(clbits) {
		return fmt.Errorf("measurement size mismatch: qubits=%d, bits=%d", len(qubits), len(clbits))
	}

	for i, qubit := range qubits {
		m := &ir.Measurement{
			Qubits: []ir.Qubit{
				qubit,
			},
		}

		if len(clbits) > 0 {
			m.Clbits = []ir.Clbit{
				clbits[i],
			}
		}

		r.ops = append(r.ops, m)
	}

	return nil
}

func (r *resolver) measure(expr *ir.MeasureExpr, target ir.Expr) error {
	reg, err := r.quantum(expr.Operand)
	if err != nil {
		return err
	}

	if target == nil {
		return r.measurement(reg.qubits, nil)
	}

	bits, err := r.measureTarget(target)
	if err != nil {
		return err
	}

	return r.measureInto(reg, bits)
}

func (r *resolver) measureInto(reg, bits register) error {
	if len(bits.clbits) == 0 {
		return fmt.Errorf("measurement target must be a bit register")
	}

	if reg.array != bits.array {
		return fmt.Errorf("measurement size mismatch: scalar and register")
	}

	seen := make(map[ir.Clbit]bool)
	for _, id := range bits.clbits {
		if seen[id] {
			return fmt.Errorf("duplicate measurement target %d", id)
		}

		seen[id] = true
	}

	return r.measurement(reg.qubits, bits.clbits)
}

func (r *resolver) call(expr *ir.CallExpr, asValue bool) (any, error) {
	function, ok := r.functions[expr.Name]
	if !ok {
		args := make([]any, len(expr.Args))
		static := true
		for i, arg := range expr.Args {
			v, err := r.numericArgument(arg)
			if err != nil {
				return nil, err
			}

			args[i] = v
			static = static && isStatic(v)
		}

		if !static {
			if expr.Name == "mod" && len(args) == 2 {
				return runtimeBinary("mod", args[0], args[1])
			}

			return runtimeValue{
				kind:  "float",
				width: value.Unsized,
			}, nil
		}

		return value.Builtin(expr.Name, args...)
	}
	if len(expr.Args) != len(function.Params) {
		return nil, fmt.Errorf("%s argument count mismatch", expr.Name)
	}

	// Evaluate all arguments in the caller before any signature expressions.
	type argument struct {
		value any
		ref   *arrayRef
	}

	args := make([]argument, len(expr.Args))
	var refs []arrayRef
	for i, arg := range expr.Args {
		var err error
		param := function.Params[i]
		switch param.Type.Kind {
		case "array":
			var ref arrayRef
			args[i].value, ref, err = r.arrayArgument(arg, param.Type.ReadOnly)
			if err != nil {
				return nil, fmt.Errorf("array parameter %q: %w", param.Name, err)
			}

			args[i].ref = &ref
			if !param.Type.ReadOnly {
				if ref.overlaps(refs) {
					return nil, fmt.Errorf("overlapping mutable array argument %q", param.Name)
				}

				refs = append(refs, ref)
			}
		case "qubit":
			args[i].value, err = r.quantum(arg)
		default:
			args[i].value, err = r.eval(arg)
			args[i].value = readBits(args[i].value)
		}
		if err != nil {
			return nil, err
		}
	}

	if r.calls >= 256 {
		return nil, fmt.Errorf("function recursion limit exceeded")
	}
	r.calls++

	values, registers := r.values, r.registers
	defer func() {
		r.calls--
		r.values, r.registers = values, registers
	}()
	r.values = maps.Clone(function.values)
	r.registers = maps.Clone(function.registers)

	var qubits []ir.Qubit
	var params []ir.Expr

	seen := make(map[ir.Qubit]bool)
	for i, param := range function.Params {
		if param.Type.Kind != "qubit" {
			v := args[i].value
			if param.Type.Kind == "array" {
				v = arrayOperand(args[i].ref.read(v))
				src, ok := v.(runtimeValue)
				if !ok || src.array == nil {
					return nil, fmt.Errorf("array parameter %q requires an array reference", param.Name)
				}

				if err := r.arrayParameter(param.Type, src); err != nil {
					return nil, fmt.Errorf("array parameter %q: %w", param.Name, err)
				}
			} else {
				dst, err := r.scalarType(param.Type)
				if err != nil {
					return nil, err
				}

				v, err = dst.convert(v)
				if err != nil {
					return nil, err
				}
			}

			params = append(params, expr.Args[i])
			delete(r.registers, param.Name)
			r.values[param.Name] = &variable{
				value:    v,
				readOnly: param.Type.ReadOnly,
			}

			continue
		}

		reg := args[i].value.(register)
		if param.Type.Size == nil {
			if reg.array {
				return nil, fmt.Errorf("expected scalar qubit for %q", param.Name)
			}
		} else {
			size, err := r.arraySize(param.Type.Size)
			if err != nil {
				return nil, err
			}

			if !reg.array || (size != value.Unsized && len(reg.qubits) != size) {
				return nil, fmt.Errorf("qubit array size mismatch for %q: expected qubit[%d]", param.Name, size)
			}
		}

		delete(r.values, param.Name)
		r.registers[param.Name] = reg
		for _, id := range reg.qubits {
			if seen[id] {
				return nil, fmt.Errorf("duplicate qubit %d in call to %q", id, expr.Name)
			}

			seen[id] = true
			qubits = append(qubits, id)
		}
	}

	var result runtimeValue
	if function.ReturnType != nil {
		typ, err := r.scalarType(*function.ReturnType)
		if err != nil {
			return nil, err
		}

		result = typ
	} else if asValue {
		return nil, fmt.Errorf("void function %q used as a value", expr.Name)
	}

	// The function body is not executed. Do not reuse values that it may
	// have changed through a mutable array or one of its slices.
	for _, ref := range refs {
		if src, ok := ref.base.value.(runtimeValue); ok && src.array != nil {
			src.array.invalidate(ref.axes, ref.bits)
		} else if src := runtimeOperand(ref.base.value); src.isBitVector() {
			src.bits = nil
			ref.base.value = src
		}
	}

	if len(qubits) > 0 {
		label := expr.Name
		if len(params) > 0 {
			label += "(" + expressionList(params) + ")"
		}

		r.ops = append(r.ops, &subroutine{
			Name:   label,
			Qubits: qubits,
		})
	} else if !asValue {
		return nil, fmt.Errorf("SVG subroutine %q has no quantum operands", expr.Name)
	}

	if !asValue {
		return nil, nil
	}

	return result, nil
}

func (r *resolver) integer(expr ir.Expr) (int64, error) {
	number, err := r.number(expr)
	if err != nil {
		return 0, err
	}

	n, err := value.Integer(number)
	if err != nil {
		return 0, fmt.Errorf("expected a static integer: %w", err)
	}

	return n, nil
}

func (r *resolver) cast(number any, typ ir.Type) (any, error) {
	width := value.Unsized
	if typ.Size != nil {
		size, err := r.integer(typ.Size)
		if err != nil {
			return nil, err
		}

		if size < 0 || size > math.MaxInt {
			return nil, fmt.Errorf("invalid size %d", size)
		}

		width = int(size)
	}

	dst := runtimeValue{kind: typ.Kind, width: width}
	return dst.convert(number)
}

func (dst runtimeValue) convert(number any) (any, error) {
	number = readBits(number)
	src := runtimeOperand(number)
	if src.array != nil {
		return nil, fmt.Errorf("expected scalar, got array")
	}

	if src.kind == "angle" && (dst.kind == "int" || dst.kind == "uint") {
		return nil, fmt.Errorf("cannot convert angle to %s", dst.kind)
	}

	if dst.kind == "bit" && src.kind == "float" {
		return nil, fmt.Errorf("expected an integer, got float64")
	}

	if err := dst.validateWidth(); err != nil {
		return nil, err
	}

	if dst.kind == "float" && src.kind == "bit" {
		return nil, fmt.Errorf("cannot convert bit to float")
	}

	if dst.dynamicWidth {
		return dst, nil
	}
	if src.kind == dst.kind && src.width == dst.width {
		dst.bits = src.bits
	}

	width := dst.width
	if isStatic(number) {
		return value.CastOperand(number, dst.kind, width)
	}

	if dst.kind == "angle" && width == value.Unsized {
		width = value.DefaultAngleWidth
	}

	if isScalarBit(number) {
		if dst.isBitVector() && width != 1 {
			return nil, fmt.Errorf("scalar bit to register requires width 1")
		}

		src.width = 1
	}

	if dst.kind == "bit" && src.kind == "" && src.width != value.Unsized && width != value.Unsized && src.width != width {
		return nil, fmt.Errorf("integer to bit width mismatch: got=%d, want=%d", src.width, width)
	}

	if isScalarBit(dst) && src.canBeInteger() && src.width > 1 {
		return nil, fmt.Errorf("integer to bit width mismatch: got=%d, want=1", src.width)
	}

	switch {
	case dst.kind == "bit" && width == value.Unsized && src.kind == "angle":
		return nil, fmt.Errorf("angle to bit requires an explicit width")
	case dst.kind == "bit" && width == value.Unsized && src.isBitVector():
		if !src.dynamicWidth && src.width != 1 {
			return nil, fmt.Errorf("expected scalar bit")
		}
	case dst.isBitVector() && src.kind == "bool" && width != 1:
		return nil, fmt.Errorf("bool to bit requires width 1")
	case src.width != value.Unsized && width != value.Unsized && src.width != width:
		if dst.kind == "bit" || src.kind == "bit" && dst.kind != "float" {
			return nil, fmt.Errorf("%s to %s width mismatch: got=%d, want=%d", src.kind, dst.kind, src.width, width)
		}
	}

	return dst, nil
}

// Runtime values retain type information for validating casts but cannot
// determine a wire count or a control modifier.
type runtimeValue struct {
	kind         string
	width        int
	array        *arrayValue
	bits         []any // Individual known and runtime bits of a partially written word.
	dynamicWidth bool  // An explicit width whose value is not yet known.
}

// Use the executor's default conversion to check numeric widths without
// allocating a bit register or assuming the value itself is zero.
func (v runtimeValue) validateWidth() error {
	if v.kind == "bit" || v.width == value.Unsized {
		return nil
	}

	if _, err := value.Cast(nil, v.kind, v.width); err != nil {
		return err
	}

	return nil
}

func (v runtimeValue) canBeInteger() bool {
	return v.array == nil && (v.kind == "" || v.kind == "int" || v.kind == "uint")
}

func (v runtimeValue) isBitVector() bool {
	return v.array == nil && v.kind == "bit" && (v.width != value.Unsized || v.dynamicWidth)
}

func isStatic(v any) bool {
	_, dynamic := v.(runtimeValue)
	return v != nil && !dynamic
}

// Gate and builtin arguments may be numeric without being statically known.
func (r *resolver) numericArgument(expr ir.Expr) (any, error) {
	v, err := r.eval(expr)
	if err != nil {
		return nil, err
	}

	if src, ok := v.(runtimeValue); ok && src.array != nil {
		return nil, fmt.Errorf("expected a number, got array")
	}

	if runtimeOperand(v).kind == "bit" {
		return nil, fmt.Errorf("bit register is not a numeric argument")
	}

	if isStatic(v) {
		if _, err := value.Number(v); err != nil {
			return nil, err
		}
	}

	return v, nil
}

func (r *resolver) number(expr ir.Expr) (any, error) {
	v, err := r.eval(expr)
	if err == nil && !isStatic(v) {
		return nil, fmt.Errorf("expression %s is not a static number", expressionText(expr))
	}

	return v, err
}

// eval records quantum calls in evaluation order. Their return values
// are unknown because the renderer does not simulate function bodies.
func (r *resolver) eval(expr ir.Expr) (any, error) {
	switch expr := expr.(type) {
	case *ir.Literal:
		return value.Literal(expr.Kind, expr.Value)
	case *ir.Identifier:
		v, ok := r.values[expr.Name]
		if variable, mutable := v.(*variable); mutable {
			return variable.value, nil
		}

		if !ok && len(r.registers[expr.Name].qubits) > 0 {
			return nil, fmt.Errorf("expected a number, got qubit %q", expr.Name)
		}

		return v, nil
	case *ir.HardwareQubit, *ir.ConcatExpr:
		return nil, fmt.Errorf("expected a number, got quantum operand")
	case *ir.CastExpr:
		if err := constant.Lookup(r.lookupConstant).CheckWidth(expr.Type, nil); err != nil {
			return nil, err
		}

		if expr.Type.Kind == "array" {
			return r.arrayValue(expr.Type, expr.Value, false, true)
		}

		v, err := r.eval(expr.Value)
		if err != nil {
			return nil, err
		}

		return r.cast(v, expr.Type)
	case *ir.UnaryExpr:
		v, err := r.eval(expr.Value)
		if err != nil {
			return nil, err
		}

		v = readBits(v)
		if !isStatic(v) {
			return runtimeUnary(expr.Operator, runtimeOperand(v))
		}

		return value.Unary(expr.Operator, v)
	case *ir.BinaryExpr:
		left, err := r.eval(expr.Left)
		if err != nil {
			return nil, err
		}

		left = readBits(left)
		if expr.Operator == "&&" || expr.Operator == "||" {
			if !isStatic(left) {
				return nil, fmt.Errorf("runtime short-circuit evaluation is unsupported in SVG")
			}

			condition, err := value.Boolean(left)
			if err != nil {
				return nil, err
			}

			if expr.Operator == "&&" && !condition || expr.Operator == "||" && condition {
				return condition, constant.Lookup(r.lookupConstant).CheckCasts(r.arraySize, expr.Right)
			}
		}

		right, err := r.eval(expr.Right)
		if err != nil {
			return nil, err
		}

		right = readBits(right)
		if !isStatic(left) || !isStatic(right) {
			return runtimeBinary(expr.Operator, left, right)
		}

		return value.Binary(expr.Operator, left, right)
	case *ir.CallExpr:
		return r.call(expr, true)
	case *ir.ArrayExpr:
		items := make([]any, len(expr.Values))
		for i, expr := range expr.Values {
			v, err := r.eval(expr)
			if err != nil {
				return nil, err
			}

			if src, ok := v.(runtimeValue); ok && src.array != nil {
				row := *src.array
				row.arrayWrites = &arrayWrites{writes: slices.Clone(src.array.writes)}
				src.array = &row
				v = src
			}

			items[i] = v
		}

		return items, nil
	case *ir.SetExpr:
		return nil, r.evalAll(expr.Values)
	case *ir.RangeExpr:
		return nil, r.evalAll([]ir.Expr{
			expr.Start,
			expr.Step,
			expr.Stop,
		})
	case *ir.IndexExpr:
		v, _, err := r.evalIndex(expr, nil)
		return v, err
	}

	return nil, nil
}

// Track a word slice through chained indices so negative indices continue
// to count from the end without changing the rules for ordinary registers.
func (r *resolver) evalIndex(expr *ir.IndexExpr, ref *arrayRef) (any, bool, error) {
	var v any
	var word bool
	var err error
	if parent, ok := expr.Value.(*ir.IndexExpr); ok {
		v, word, err = r.evalIndex(parent, ref)
	} else {
		v, err = r.eval(expr.Value)
	}

	if err != nil {
		return nil, false, err
	}

	src, dynamic := v.(runtimeValue)
	if dynamic && src.array != nil {
		if ref != nil && src.kind == "bit" && ref.source.array == nil {
			ref.source = src
		}

		out, err := r.indexArray(src, expr.Indices, ref)
		return out, false, err
	}

	if len(expr.Indices) != 1 {
		return nil, false, fmt.Errorf("expected one register index")
	}

	src = runtimeOperand(v)
	first := src.isWord()
	if !first && !src.isBitVector() {
		return nil, false, fmt.Errorf("cannot index %s", expressionText(expr.Value))
	}

	word = word || first
	if src.dynamicWidth {
		return runtimeValue{
			kind:         "bit",
			width:        value.Unsized,
			dynamicWidth: true,
		}, word, r.evalAll(expr.Indices)
	}

	indices, multiple, err := r.indices(expr.Indices[0], src.width, word)
	if err != nil {
		return nil, false, err
	}

	if ref != nil && !word {
		if ref.bits != nil {
			next := make([]int64, len(indices))
			for i, n := range indices {
				next[i] = ref.bits[n]
			}

			ref.bits = next
		} else {
			ref.bits = indices
		}
	}

	multiple = multiple || first
	if src.bits != nil {
		return selectBits(src.bits, indices, multiple), word, nil
	}
	if dynamic {
		width := value.Unsized
		if multiple {
			width = len(indices)
		}

		return runtimeValue{
			kind:  "bit",
			width: width,
		}, word, nil
	}
	if first {
		v, err = value.Cast(v, "bit", src.width)
		if err != nil {
			return nil, false, err
		}
	}

	bits := v.([]bool)
	if !multiple {
		return value.Bit(bits[indices[0]]), word, nil
	}

	result := make([]bool, len(indices))
	for i, index := range indices {
		result[i] = bits[index]
	}

	return result, word, nil
}

func (v runtimeValue) isWord() bool {
	return (v.kind == "int" || v.kind == "uint" || v.kind == "angle") && (v.dynamicWidth || v.width > 0)
}

func (r *resolver) evalAll(exprs []ir.Expr) error {
	for _, expr := range exprs {
		if _, err := r.eval(expr); err != nil {
			return err
		}
	}

	return nil
}

func gateName(gate *ir.Gate, name string) string {
	var b strings.Builder
	for _, mod := range gate.Modifiers {
		switch mod.Kind {
		case ir.Inv:
			b.WriteString("inv @ ")
		case ir.Pow:
			fmt.Fprintf(&b, "pow(%g) @ ", mod.Power)
		}
	}

	b.WriteString(name)
	return b.String()
}

func phaseText(gate *ir.GateCall) string {
	var b strings.Builder
	for _, mod := range gate.Modifiers {
		b.WriteString(string(mod.Kind))
		if mod.Argument != nil {
			b.WriteByte('(')
			b.WriteString(expressionText(mod.Argument))
			b.WriteByte(')')
		}

		b.WriteByte('@')
	}

	b.WriteString("gphase(")
	b.WriteString(expressionList(gate.Params))
	b.WriteByte(')')
	return b.String()
}

func expressionList(exprs []ir.Expr) string {
	parts := make([]string, len(exprs))
	for i, expr := range exprs {
		parts[i] = expressionText(expr)
	}

	return strings.Join(parts, ",")
}

func typeText(t ir.Type) string {
	if t.Kind == "array" && t.Element != nil {
		return "array[" + typeText(*t.Element) + "," + expressionList(t.Dimensions) + "]"
	}

	if t.Size != nil {
		return t.Kind + "[" + expressionText(t.Size) + "]"
	}

	return t.Kind
}

func expressionText(expr ir.Expr) string {
	switch expr := expr.(type) {
	case nil:
		return ""
	case *ir.Literal:
		if expr.Kind == "bitstring" {
			return strconv.Quote(fmt.Sprint(expr.Value))
		}

		if n, ok := expr.Value.(float64); ok {
			text := strconv.FormatFloat(n, 'g', -1, 64)
			if !strings.ContainsAny(text, ".eE") {
				text += ".0"
			}

			return text
		}

		return fmt.Sprint(expr.Value)
	case *ir.Identifier:
		return expr.Name
	case *ir.UnaryExpr:
		text := expressionText(expr.Value)
		switch expr.Value.(type) {
		case *ir.BinaryExpr, *ir.UnaryExpr:
			text = "(" + text + ")"
		}

		return expr.Operator + text
	case *ir.BinaryExpr:
		left, right := expressionText(expr.Left), expressionText(expr.Right)
		_, binary := expr.Left.(*ir.BinaryExpr)
		_, unary := expr.Left.(*ir.UnaryExpr)
		if binary || (unary && expr.Operator == "**") {
			left = "(" + left + ")"
		}

		switch expr.Right.(type) {
		case *ir.BinaryExpr, *ir.UnaryExpr:
			right = "(" + right + ")"
		}

		return left + expr.Operator + right
	case *ir.IndexExpr:
		base := expressionText(expr.Value)
		switch expr.Value.(type) {
		case *ir.BinaryExpr, *ir.UnaryExpr:
			base = "(" + base + ")"
		}

		return base + "[" + expressionList(expr.Indices) + "]"
	case *ir.RangeExpr:
		step := ""
		if expr.Step != nil {
			step = expressionText(expr.Step) + ":"
		}

		return expressionText(expr.Start) + ":" + step + expressionText(expr.Stop)
	case *ir.SetExpr:
		return "{" + expressionList(expr.Values) + "}"
	case *ir.ArrayExpr:
		return "{" + expressionList(expr.Values) + "}"
	case *ir.HardwareQubit:
		return fmt.Sprintf("$%d", expr.Index)
	case *ir.CastExpr:
		return typeText(expr.Type) + "(" + expressionText(expr.Value) + ")"
	case *ir.CallExpr:
		return expr.Name + "(" + expressionList(expr.Args) + ")"
	case *ir.MeasureExpr:
		return "measure " + expressionText(expr.Operand)
	case *ir.ConcatExpr:
		var parts []string
		for _, part := range expr.Values {
			parts = append(parts, expressionText(part))
		}

		return strings.Join(parts, "++")
	default:
		return "?"
	}
}
