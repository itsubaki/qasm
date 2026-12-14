package svg

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/itsubaki/qasm/angle"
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

type resolver struct {
	qubits    []ir.Wire
	clbits    []ir.Wire
	ops       []ir.Op
	phases    []string
	registers map[string]register
	values    map[string]any
	functions map[string]*ir.FunctionDefinition
	gates     map[string]int
	hardware  map[int64]ir.Qubit
	ended     bool
}

func newResolver(circuit *ir.Circuit) *resolver {
	return &resolver{
		qubits:    slices.Clone(circuit.Qubits),
		clbits:    slices.Clone(circuit.Clbits),
		registers: make(map[string]register),
		functions: make(map[string]*ir.FunctionDefinition),
		hardware:  make(map[int64]ir.Qubit),
		values: map[string]any{
			"pi":    math.Pi,
			"π":     math.Pi,
			"tau":   2 * math.Pi,
			"τ":     2 * math.Pi,
			"euler": math.E,
			"ℇ":     math.E,
		},
		gates: map[string]int{
			"U":      1,
			"gphase": 0,
		},
	}
}

func (r *resolver) resolve(ops []ir.Op) error {
	for _, op := range ops {
		if function, ok := op.(*ir.FunctionDefinition); ok {
			r.functions[function.Name] = function
		}
	}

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
		r.gates[op.Name] = len(op.Qubits)
		return nil
	case *ir.FunctionDefinition:
		return nil
	case *ir.GateCall:
		return r.gateCall(op)
	case *ir.Gate:
		return r.gate(op, "")
	case *ir.Measurement:
		return r.measurement(op.Qubits, op.Clbits)
	case *ir.Reset:
		// Resets are omitted from the diagram, as in the original renderer.
		if op.Operand != nil {
			_, err := r.quantum(op.Operand)
			return err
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
			r.ops = append(r.ops, &ir.Barrier{Qubits: qubits})
		}

		return nil
	case *ir.Alias:
		reg, err := r.quantum(op.Value)
		if err != nil {
			return err
		}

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
			return r.call(expr)
		default:
			return fmt.Errorf("unsupported SVG expression %T", expr)
		}
	case *ir.Block:
		registers, values, functions, gates := r.registers, r.values, r.functions, r.gates
		defer func() { r.registers, r.values, r.functions, r.gates = registers, values, functions, gates }()

		r.registers, r.values, r.functions, r.gates = maps.Clone(registers), maps.Clone(values), maps.Clone(functions), maps.Clone(gates)
		return r.resolve(op.Body)
	case *ir.End:
		r.ended = true
		return nil
	default:
		return fmt.Errorf("unsupported SVG operation %T", op)
	}
}

func (r *resolver) declaration(op *ir.Declaration) error {
	if op.Type.Kind != "qubit" && op.Type.Kind != "bit" {
		// Only static numeric values needed for wire allocation are evaluated.
		if _, ok := op.Value.(*ir.MeasureExpr); ok {
			return fmt.Errorf("measurement target must be a bit register")
		}

		var number any
		if op.Value != nil && !op.Input {
			if value, err := r.number(op.Value); err == nil {
				converted, err := r.cast(value, op.Type)
				if err != nil {
					return err
				}

				number = converted
			}
		}

		delete(r.values, op.Name)
		delete(r.registers, op.Name)
		if number != nil {
			r.values[op.Name] = number
		}

		return nil
	}

	delete(r.values, op.Name)
	delete(r.registers, op.Name)

	size := int64(1)
	if op.Type.Size != nil {
		s, err := r.integer(op.Type.Size)
		if err != nil {
			return err
		}

		if s < 1 || s > int64(math.MaxInt) {
			return fmt.Errorf("invalid register size %d", s)
		}

		size = s
	}

	var qubits []ir.Qubit
	var clbits []ir.Clbit
	array := op.Type.Size != nil

	for i := range int(size) {
		var index *int
		if array {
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

	if measure, ok := op.Value.(*ir.MeasureExpr); ok {
		return r.measure(measure, &ir.Identifier{
			Name: op.Name,
		})
	}

	return nil
}

func (r *resolver) operand(expr ir.Expr) (register, error) {
	switch expr := expr.(type) {
	case *ir.Identifier:
		reg, ok := r.registers[expr.Name]
		if !ok {
			return register{}, fmt.Errorf("undefined register %q", expr.Name)
		}

		return reg, nil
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

		indices, array, err := r.indices(expr.Indices[0], reg.size())
		if err != nil {
			return register{}, err
		}

		var qubits []ir.Qubit
		var clbits []ir.Clbit
		for _, i := range indices {
			if i < 0 || i >= int64(reg.size()) {
				return register{}, fmt.Errorf("register index %d out of range for size %d", i, reg.size())
			}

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
		for _, expr := range expr.Values {
			part, err := r.quantum(expr)
			if err != nil {
				return register{}, err
			}

			qubits = append(qubits, part.qubits...)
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

func (r *resolver) indices(expr ir.Expr, size int) ([]int64, bool, error) {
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
		start, step, stop := int64(0), int64(1), int64(size-1)
		for _, bound := range []struct {
			expr ir.Expr
			out  *int64
		}{
			{
				expr: expr.Start,
				out:  &start,
			},
			{
				expr: expr.Step,
				out:  &step,
			},
			{
				expr: expr.Stop,
				out:  &stop,
			},
		} {
			if bound.expr != nil {
				value, err := r.integer(bound.expr)
				if err != nil {
					return nil, false, err
				}

				*bound.out = value
			}
		}

		if step == 0 || start < 0 || start >= int64(size) || stop < 0 || stop >= int64(size) {
			return nil, false, fmt.Errorf("invalid register range")
		}

		var indices []int64
		for i := start; step > 0 && i <= stop || step < 0 && i >= stop; {
			indices = append(indices, i)
			if step > 0 && i > math.MaxInt64-step || step < 0 && i < math.MinInt64-step {
				break
			}

			i += step
		}

		return indices, true, nil
	default:
		index, err := r.integer(expr)
		return []int64{index}, false, err
	}
}

func (r *resolver) gateCall(op *ir.GateCall) error {
	if op.Duration != nil {
		return fmt.Errorf("gate durations are unsupported in SVG")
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

	var modifiers []ir.Modifier
	var controlCount int
	for _, modifier := range op.Modifiers {
		mod := ir.Modifier{
			Kind: modifier.Kind,
		}

		switch modifier.Kind {
		case ir.Ctrl, ir.NegCtrl:
			count, err := r.integer(modifier.Argument)
			if err != nil {
				return err
			}

			if count < 1 || count > int64(len(operands)) {
				return fmt.Errorf("invalid control count %d", count)
			}

			mod.Count = int(count)
			controlCount += mod.Count
		case ir.Pow:
			power, err := r.number(modifier.Argument)
			if err != nil {
				return err
			}

			mod.Power, err = float(power)
			if err != nil {
				return err
			}
		}

		modifiers = append(modifiers, mod)
	}

	arity, ok := r.gates[op.Name]
	if !ok {
		return fmt.Errorf("undefined gate %q", op.Name)
	}

	if len(operands) != arity+controlCount {
		return fmt.Errorf("%s expects %d operands, got %d", op.Name, arity+controlCount, len(operands))
	}

	var phase string
	if op.Name == "gphase" {
		phase = phaseText(op)
	}

	for i := range size {
		gate := &ir.Gate{Name: op.Name, Modifiers: modifiers}
		for _, operand := range operands {
			var index int
			if operand.array {
				index = i
			}

			gate.Qubits = append(gate.Qubits, operand.qubits[index])
		}

		if err := r.gate(gate, phase); err != nil {
			return err
		}
	}

	return nil
}

func (r *resolver) gate(op *ir.Gate, phase string) error {
	controls, err := op.Controls()
	if err != nil {
		return err
	}

	seen := make(map[ir.Qubit]bool)
	for _, qubit := range op.Qubits {
		if seen[qubit] {
			return fmt.Errorf("duplicate qubit %d", qubit)
		}

		seen[qubit] = true
	}

	if op.Name != "gphase" {
		r.ops = append(r.ops, op)
		return nil
	}

	if len(op.Qubits) != len(controls) {
		return fmt.Errorf("gphase control operand mismatch")
	}

	if len(controls) == 0 {
		if phase == "" {
			params := make([]string, len(op.Params))
			for i, value := range op.Params {
				params[i] = fmt.Sprint(value)
			}

			phase = strings.ToLower(gateName(op)) + "(" + strings.Join(params, ",") + ")"
		}

		r.phases = append(r.phases, phase)
		return nil
	}

	// A controlled global phase is P on the last control. A negative last
	// control is represented by X P X, preserving the remaining controls.
	gate := *op
	gate.Name = "P"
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
	if negative {
		r.ops = append(r.ops, &ir.Gate{
			Name:   "X",
			Qubits: target,
		})
	}

	r.ops = append(r.ops, &gate)
	if negative {
		r.ops = append(r.ops, &ir.Gate{
			Name:   "X",
			Qubits: target,
		})
	}

	return nil
}

func (r *resolver) measurement(qubits []ir.Qubit, clbits []ir.Clbit) error {
	if len(clbits) > 0 && len(qubits) != len(clbits) {
		return fmt.Errorf("measurement size mismatch: qubits=%d, bits=%d", len(qubits), len(clbits))
	}

	for i, qubit := range qubits {
		m := &ir.Measurement{
			Qubits: []ir.Qubit{qubit},
		}

		if len(clbits) > 0 {
			m.Clbits = []ir.Clbit{clbits[i]}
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

	bits, err := r.operand(target)
	if err != nil {
		return err
	}

	if len(bits.clbits) == 0 {
		return fmt.Errorf("measurement target must be a bit register")
	}

	return r.measurement(reg.qubits, bits.clbits)
}

func (r *resolver) call(expr *ir.CallExpr) error {
	function, ok := r.functions[expr.Name]
	if !ok {
		return fmt.Errorf("unsupported SVG function %q", expr.Name)
	}

	if len(expr.Args) != len(function.Params) {
		return fmt.Errorf("%s argument count mismatch", expr.Name)
	}

	var qubits []ir.Qubit
	for i, arg := range expr.Args {
		if function.Params[i].Type.Kind != "qubit" {
			continue
		}

		reg, err := r.quantum(arg)
		if err != nil {
			return err
		}

		qubits = append(qubits, reg.qubits...)
	}

	if len(qubits) == 0 {
		return fmt.Errorf("SVG subroutine %q has no quantum operands", expr.Name)
	}

	r.ops = append(r.ops, &subroutine{
		Name:   strings.ToUpper(expr.Name),
		Qubits: qubits,
	})

	return nil
}

func (r *resolver) integer(expr ir.Expr) (int64, error) {
	number, err := r.number(expr)
	if err != nil {
		return 0, err
	}

	switch number := number.(type) {
	case int:
		return int64(number), nil
	case int64:
		return number, nil
	case uint:
		if uint64(number) > math.MaxInt64 {
			return 0, fmt.Errorf("static integer out of range")
		}

		return int64(number), nil
	default:
		return 0, fmt.Errorf("expected a static integer, got %T", number)
	}
}

func (r *resolver) cast(number any, typ ir.Type) (any, error) {
	width := int64(64)
	if typ.Size != nil {
		size, err := r.integer(typ.Size)
		if err != nil {
			return nil, err
		}

		width = size
	}

	switch typ.Kind {
	case "int", "uint":
		if width < 1 || width > 64 {
			return nil, fmt.Errorf("unsupported integer width %d", width)
		}

		var bits uint64
		switch number := number.(type) {
		case int:
			bits = uint64(number)
		case int64:
			bits = uint64(number)
		case uint:
			bits = uint64(number)
		case float64:
			if math.IsNaN(number) || math.IsInf(number, 0) || number < math.MinInt64 || number >= math.Exp2(64) {
				return nil, fmt.Errorf("integer out of range")
			}

			if number < 0 {
				bits = uint64(int64(number))
			} else {
				bits = uint64(number)
			}
		default:
			return nil, fmt.Errorf("expected a static number, got %T", number)
		}

		bits &= math.MaxUint64 >> (64 - width)
		if typ.Kind == "uint" {
			return uint(bits), nil
		}

		if width < 64 && bits&(1<<(width-1)) != 0 {
			bits |= math.MaxUint64 << width
		}

		return int64(bits), nil
	case "float", "angle":
		n, err := float(number)
		if err != nil {
			return nil, err
		}

		if typ.Size != nil {
			if typ.Kind == "float" && width != 32 && width != 64 || typ.Kind == "angle" && (width < 1 || width > 64) {
				return nil, fmt.Errorf("unsupported %s width %d", typ.Kind, width)
			}

			if typ.Kind == "float" && width == 32 {
				return float64(float32(n)), nil
			}

			if typ.Kind == "angle" {
				return angle.New(uint(width), n).Radian(), nil
			}
		}

		return n, nil
	default:
		// Other declaration types do not provide static numeric values for SVG.
		return nil, nil
	}
}

func (r *resolver) number(expr ir.Expr) (any, error) {
	switch expr := expr.(type) {
	case *ir.Literal:
		if expr.Kind == "" {
			switch expr.Value.(type) {
			case int, int64, float64:
				return expr.Value, nil
			}
		}
	case *ir.Identifier:
		if number, ok := r.values[expr.Name]; ok {
			return number, nil
		}
	case *ir.UnaryExpr:
		number, err := r.number(expr.Value)
		if err != nil {
			return nil, err
		}

		switch expr.Operator {
		case "+":
			result, err := value.New(number).Positive()
			if err != nil {
				return nil, err
			}

			return result.Value(), nil
		case "-":
			result, err := value.New(number).Negative()
			if err != nil {
				return nil, err
			}

			return result.Value(), nil
		case "~":
			result, err := value.New(number).BitNot()
			if err != nil {
				return nil, err
			}

			return result.Value(), nil
		default:
			return nil, fmt.Errorf("unsupported static operator %q", expr.Operator)
		}
	case *ir.BinaryExpr:
		left, err := r.number(expr.Left)
		if err != nil {
			return nil, err
		}

		right, err := r.number(expr.Right)
		if err != nil {
			return nil, err
		}

		a, b := value.New(left), value.New(right)
		switch expr.Operator {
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
		case "/":
			result, err := a.Div(b)
			if err != nil {
				return nil, err
			}

			return result.Value(), nil
		case "%":
			result, err := a.Mod(b)
			if err != nil {
				return nil, err
			}

			return result.Value(), nil
		case "**":
			result, err := a.Pow(b)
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
			return nil, fmt.Errorf("unsupported static operator %q", expr.Operator)
		}
	}

	return nil, fmt.Errorf("expression %s is not a static number", expressionText(expr))
}

func float(number any) (float64, error) {
	var result float64
	switch number := number.(type) {
	case int:
		result = float64(number)
	case int64:
		result = float64(number)
	case float64:
		result = number
	case uint:
		result = float64(number)
	default:
		return 0, fmt.Errorf("expected a static number, got %T", number)
	}

	if math.IsNaN(result) || math.IsInf(result, 0) {
		return 0, fmt.Errorf("expected a finite number")
	}

	return result, nil
}

func gateName(gate *ir.Gate) string {
	var b strings.Builder
	for _, mod := range gate.Modifiers {
		switch mod.Kind {
		case ir.Inv:
			b.WriteString("inv @ ")
		case ir.Pow:
			fmt.Fprintf(&b, "pow(%g) @ ", mod.Power)
		}
	}

	b.WriteString(strings.ToUpper(gate.Name))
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
	for i, param := range gate.Params {
		if i > 0 {
			b.WriteByte(',')
		}

		b.WriteString(expressionText(param))
	}

	b.WriteByte(')')
	return b.String()
}

func expressionText(expr ir.Expr) string {
	switch expr := expr.(type) {
	case *ir.Literal:
		return fmt.Sprint(expr.Value)
	case *ir.Identifier:
		return expr.Name
	case *ir.UnaryExpr:
		text := expressionText(expr.Value)
		if _, ok := expr.Value.(*ir.BinaryExpr); ok {
			text = "(" + text + ")"
		}

		return expr.Operator + text
	case *ir.BinaryExpr:
		left, right := expressionText(expr.Left), expressionText(expr.Right)
		if _, ok := expr.Left.(*ir.BinaryExpr); ok {
			left = "(" + left + ")"
		}

		if _, ok := expr.Right.(*ir.BinaryExpr); ok {
			right = "(" + right + ")"
		}

		return left + expr.Operator + right
	case *ir.IndexExpr:
		var indices []string
		for _, index := range expr.Indices {
			indices = append(indices, expressionText(index))
		}

		return expressionText(expr.Value) + "[" + strings.Join(indices, ",") + "]"
	case *ir.CastExpr:
		name := expr.Type.Kind
		if expr.Type.Size != nil {
			name += "[" + expressionText(expr.Type.Size) + "]"
		}

		return name + "(" + expressionText(expr.Value) + ")"
	case *ir.CallExpr:
		var args []string
		for _, arg := range expr.Args {
			args = append(args, expressionText(arg))
		}

		return expr.Name + "(" + strings.Join(args, ",") + ")"
	default:
		return fmt.Sprintf("%T", expr)
	}
}
