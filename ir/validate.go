package ir

import (
	"fmt"
	"math"
	"reflect"
)

// Validate checks operand bounds, distinct operands, modifier fields, and local
// references in resolved composite bodies, plus structured expressions and
// control-flow graphs. Expression evaluation and runtime type semantics belong
// to the optimizer or executor.
func Validate(circuit *Circuit) error {
	if circuit == nil {
		return fmt.Errorf("nil circuit")
	}

	numQubits := len(circuit.Qubits)
	numClbits := len(circuit.Clbits)

	visiting := make(map[*Gate]bool)
	for i, op := range circuit.Ops {
		if err := validate(op, numQubits, numClbits, visiting, flowContext{}); err != nil {
			return fmt.Errorf("operation[%d]: %w", i, err)
		}
	}

	return nil
}

func validate(op Op, numQubits, numClbits int, visiting map[*Gate]bool, flow flowContext) error {
	qubits := func(ids []Qubit, size int) error {
		seen := make(map[Qubit]bool)
		for _, id := range ids {
			if id < 0 || int(id) >= size {
				return fmt.Errorf("qubit %d out of range for size %d", id, size)
			}

			if seen[id] {
				return fmt.Errorf("duplicate qubit %d", id)
			}

			seen[id] = true
		}

		return nil
	}

	switch op := op.(type) {
	case *Gate:
		targets, err := op.Targets()
		if err != nil {
			return err
		}

		if op.Name == "" {
			return fmt.Errorf("gate has no name")
		}

		if err := qubits(op.Qubits, numQubits); err != nil {
			return err
		}

		for _, param := range op.Params {
			if math.IsNaN(param) || math.IsInf(param, 0) {
				return fmt.Errorf("gate %q parameter must be finite", op.Name)
			}
		}

		if visiting[op] {
			return fmt.Errorf("recursive gate %q", op.Name)
		}

		visiting[op] = true
		defer delete(visiting, op)

		for i, child := range op.Body {
			switch child.(type) {
			case *Gate, *Barrier, *Nop:
			default:
				return fmt.Errorf("gate %q body[%d]: non-unitary gate operation %T", op.Name, i, child)
			}

			if err := validate(child, len(targets), 0, visiting, flowContext{
				inGate:   true,
				resolved: true,
			}); err != nil {
				return fmt.Errorf("gate %q body[%d]: %w", op.Name, i, err)
			}
		}

		return nil
	case *Measurement:
		if op == nil {
			return fmt.Errorf("nil measurement")
		}

		if len(op.Qubits) == 0 {
			return fmt.Errorf("measurement has no qubits")
		}

		if err := qubits(op.Qubits, numQubits); err != nil {
			return err
		}

		if len(op.Clbits) != 0 && len(op.Clbits) != len(op.Qubits) {
			return fmt.Errorf("measurement size mismatch: qubits=%d, clbits=%d", len(op.Qubits), len(op.Clbits))
		}

		seen := make(map[Clbit]bool)
		for _, clbit := range op.Clbits {
			if clbit < 0 || int(clbit) >= numClbits {
				return fmt.Errorf("clbit %d out of range for size %d", clbit, numClbits)
			}

			if seen[clbit] {
				return fmt.Errorf("duplicate clbit %d", clbit)
			}

			seen[clbit] = true
		}

		return nil
	case *Reset:
		if op == nil {
			return fmt.Errorf("nil reset")
		}

		if op.Operand != nil {
			if len(op.Qubits) > 0 {
				return fmt.Errorf("reset mixes resolved and symbolic operands")
			}

			return walk(op.Operand, numQubits, numClbits, make(map[any]bool), flow)
		}

		if len(op.Qubits) == 0 {
			return fmt.Errorf("reset has no qubits")
		}

		return qubits(op.Qubits, numQubits)
	case *Nop:
		if op == nil {
			return fmt.Errorf("nil nop")
		}

		if flow.resolved && len(op.Operands) > 0 {
			return fmt.Errorf("symbolic nop operands in resolved gate")
		}

		if len(op.Operands) > 0 && len(op.Qubits) > 0 {
			return fmt.Errorf("nop mixes resolved and symbolic operands")
		}

		for _, operand := range op.Operands {
			if err := walk(operand, numQubits, numClbits, make(map[any]bool), flow); err != nil {
				return err
			}
		}

		// Unlike gates, a nop permits repeated references to the same wire.
		for _, id := range op.Qubits {
			if err := qubits([]Qubit{id}, numQubits); err != nil {
				return err
			}
		}

		return nil
	case *Barrier:
		if op == nil {
			return fmt.Errorf("nil barrier")
		}

		if flow.resolved && len(op.Operands) > 0 {
			return fmt.Errorf("symbolic barrier operands in resolved gate")
		}

		if len(op.Operands) > 0 {
			if len(op.Qubits) > 0 {
				return fmt.Errorf("barrier mixes resolved and symbolic operands")
			}

			for _, operand := range op.Operands {
				if err := walk(operand, numQubits, numClbits, make(map[any]bool), flow); err != nil {
					return err
				}
			}
		}

		return qubits(op.Qubits, numQubits)
	default:
		return walk(op, numQubits, numClbits, make(map[any]bool), flow)
	}
}

type flowContext struct {
	local      bool
	resolved   bool
	inGate     bool
	inFunction bool
	inLoop     bool
}

// walk checks the structured representation without evaluating expressions or
// choosing control-flow paths. The compiler checks names; value-dependent type
// and operand checks are deferred until expressions are resolved.
func walk(node any, numQubits, numClbits int, visiting map[any]bool, flow flowContext) error {
	if flow.inGate {
		if op, ok := node.(Op); ok {
			switch op.(type) {
			case *Gate, *GateCall, *Barrier, *Nop, *Block, *For:
			default:
				return fmt.Errorf("non-unitary gate operation %T", op)
			}
		}
	}

	switch node := node.(type) {
	case *Gate, *Measurement, *Reset, *Barrier, *Nop:
		return validate(node.(Op), numQubits, numClbits, make(map[*Gate]bool), flow)
	case *Literal, *Identifier, *HardwareQubit, *UnaryExpr, *BinaryExpr, *IndexExpr,
		*RangeExpr, *ArrayExpr, *SetExpr, *ConcatExpr, *CallExpr, *CastExpr, *MeasureExpr,
		*Type, *Declaration, *Alias, *GateCall, *GateDefinition, *FunctionDefinition,
		*Assignment, *ExpressionStatement, *Block, *If, *While, *For, *Switch,
		*Return, *Break, *Continue, *End:
	default:
		return fmt.Errorf("unsupported operation %T", node)
	}

	if reflect.ValueOf(node).IsNil() {
		return fmt.Errorf("nil %T", node)
	}

	if visiting[node] {
		return fmt.Errorf("recursive IR node %T", node)
	}

	visiting[node] = true
	defer delete(visiting, node)

	var children []any
	expressions := func(exprs []Expr) {
		for _, expr := range exprs {
			children = append(children, expr)
		}
	}

	body := func(ops []Op) {
		flow.local = true
		for _, op := range ops {
			children = append(children, op)
		}
	}

	switch node := node.(type) {
	case *Literal:
		switch value := node.Value.(type) {
		case bool, int64:
			if node.Kind != "" {
				return fmt.Errorf("unexpected literal kind %q", node.Kind)
			}
		case float64:
			if node.Kind != "" || math.IsNaN(value) || math.IsInf(value, 0) {
				return fmt.Errorf("invalid numeric literal")
			}
		case string:
			if node.Kind != "bitstring" && node.Kind != "duration" && node.Kind != "imaginary" {
				return fmt.Errorf("unexpected string literal kind %q", node.Kind)
			}
		default:
			return fmt.Errorf("unsupported literal %T", value)
		}
	case *Identifier:
		if node.Name == "" {
			return fmt.Errorf("identifier has no name")
		}
	case *HardwareQubit:
		if flow.inGate {
			return fmt.Errorf("physical qubit cannot be referenced inside a gate definition")
		}
		if node.Index < 0 {
			return fmt.Errorf("negative hardware qubit")
		}
	case *UnaryExpr:
		if node.Operator != "+" && node.Operator != "-" && node.Operator != "!" && node.Operator != "~" {
			return fmt.Errorf("unsupported unary operator %q", node.Operator)
		}

		children = append(children, node.Value)
	case *BinaryExpr:
		switch node.Operator {
		case "+", "-", "*", "/", "%", "**", "==", "!=", "<", "<=", ">", ">=", "&", "|", "^", "<<", ">>", "&&", "||":
		default:
			return fmt.Errorf("unsupported binary operator %q", node.Operator)
		}

		children = append(children, node.Left, node.Right)
	case *IndexExpr:
		if len(node.Indices) == 0 {
			return fmt.Errorf("index expression has no indices")
		}

		children = append(children, node.Value)
		expressions(node.Indices)
	case *RangeExpr:
		for _, expr := range []Expr{node.Start, node.Step, node.Stop} {
			if expr != nil {
				children = append(children, expr)
			}
		}
	case *ArrayExpr:
		expressions(node.Values)
	case *SetExpr:
		expressions(node.Values)
	case *ConcatExpr:
		if len(node.Values) == 0 {
			return fmt.Errorf("empty concatenation")
		}

		expressions(node.Values)
	case *CallExpr:
		if node.Name == "" {
			return fmt.Errorf("call has no name")
		}

		expressions(node.Args)
	case *CastExpr:
		children = append(children, &node.Type, node.Value)
	case *MeasureExpr:
		children = append(children, node.Operand)
	case *Type:
		switch node.Kind {
		case "qubit", "bit", "int", "uint", "float", "angle", "bool", "duration", "stretch", "complex", "array":
		default:
			return fmt.Errorf("unsupported type %q", node.Kind)
		}

		if node.Size != nil {
			children = append(children, node.Size)
		}

		if node.Element != nil {
			children = append(children, node.Element)
		}

		if node.Kind == "array" && node.Element == nil {
			return fmt.Errorf("array has no element type")
		}

		if node.Rank != nil {
			children = append(children, node.Rank)
		}

		expressions(node.Dimensions)
	case *Declaration:
		if flow.local && (node.Input || node.Output || node.Type.Kind == "qubit" || node.Type.Kind == "array") {
			return fmt.Errorf("declaration %q requires global scope", node.Name)
		}

		if node.Type.Kind == "qubit" && (node.Value != nil || node.Constant || node.Input || node.Output) {
			return fmt.Errorf("qubit declaration %q cannot have an initializer, const or I/O qualifier", node.Name)
		}

		invalidInput := node.Input && (node.Output || node.Value != nil)
		invalidConstant := node.Constant && (node.Output || node.Value == nil)
		if node.Name == "" || invalidInput || invalidConstant {
			return fmt.Errorf("invalid declaration %q", node.Name)
		}

		children = append(children, &node.Type)
		if node.Value != nil {
			children = append(children, node.Value)
		}
	case *Alias:
		if node.Name == "" {
			return fmt.Errorf("alias has no name")
		}

		children = append(children, node.Value)
	case *GateCall:
		if node.Name == "" {
			return fmt.Errorf("gate call has no name")
		}

		expressions(node.Params)
		expressions(node.Operands)

		for _, mod := range node.Modifiers {
			switch mod.Kind {
			case Inv:
				if mod.Argument != nil {
					return fmt.Errorf("inv modifier has an argument")
				}
			case Ctrl, NegCtrl, Pow:
				children = append(children, mod.Argument)
			default:
				return fmt.Errorf("unknown modifier %q", mod.Kind)
			}
		}

		if node.Duration != nil {
			children = append(children, node.Duration)
		}
	case *GateDefinition:
		if flow.local {
			return fmt.Errorf("definition %q requires global scope", node.Name)
		}

		if node.Name == "" || len(node.Qubits) == 0 {
			return fmt.Errorf("invalid gate definition %q", node.Name)
		}

		names := make(map[string]bool)
		for _, group := range [][]string{node.Params, node.Qubits} {
			for _, name := range group {
				if name == "" {
					return fmt.Errorf("gate parameter has no name")
				}
				if names[name] {
					return fmt.Errorf("duplicate gate parameter %q", name)
				}
				names[name] = true
			}
		}

		flow = flowContext{inGate: true}
		numQubits = len(node.Qubits)
		body(node.Body)
	case *FunctionDefinition:
		if flow.local {
			return fmt.Errorf("definition %q requires global scope", node.Name)
		}

		// Functions access wires through named parameters only.
		numQubits, numClbits = 0, 0
		flow = flowContext{inFunction: true}

		if node.Name == "" {
			return fmt.Errorf("function has no name")
		}

		names := make(map[string]bool)
		for i := range node.Params {
			if node.Params[i].Name == "" {
				return fmt.Errorf("parameter has no name")
			}

			if names[node.Params[i].Name] {
				return fmt.Errorf("duplicate function parameter %q", node.Params[i].Name)
			}

			names[node.Params[i].Name] = true
			children = append(children, &node.Params[i].Type)
		}

		if node.ReturnType != nil {
			children = append(children, node.ReturnType)
		}

		body(node.Body)
	case *Assignment:
		switch node.Target.(type) {
		case *Identifier, *IndexExpr:
		default:
			return fmt.Errorf("invalid assignment target %T", node.Target)
		}

		switch node.Operator {
		case "=", "+=", "-=", "*=", "/=", "%=", "**=", "&=", "|=", "^=", "<<=", ">>=":
		default:
			return fmt.Errorf("unsupported assignment operator %q", node.Operator)
		}

		children = append(children, node.Target, node.Value)
	case *ExpressionStatement:
		children = append(children, node.Expression)
	case *Block:
		body(node.Body)
	case *If:
		children = append(children, node.Condition)
		body(node.Then)
		body(node.Else)
	case *While:
		flow.inLoop = true
		children = append(children, node.Condition)
		body(node.Body)
	case *For:
		flow.inLoop = true
		if node.Variable == "" {
			return fmt.Errorf("for loop has no variable")
		}

		children = append(children, &node.Type, node.Iterable)
		body(node.Body)
	case *Switch:
		children = append(children, node.Value)
		if len(node.Cases) == 0 || len(node.Cases) == 1 && node.Cases[0].Default {
			return fmt.Errorf("switch requires at least one case")
		}

		for i, item := range node.Cases {
			if item.Default != (len(item.Values) == 0) {
				return fmt.Errorf("invalid switch case")
			}

			if item.Default && i != len(node.Cases)-1 {
				return fmt.Errorf("invalid switch case: default must be last")
			}

			expressions(item.Values)
			body(item.Body)
		}
	case *Break:
		if !flow.inLoop {
			return fmt.Errorf("break outside loop")
		}
	case *Continue:
		if !flow.inLoop {
			return fmt.Errorf("continue outside loop")
		}
	case *Return:
		if !flow.inFunction {
			return fmt.Errorf("return outside function")
		}
		if node.Value != nil {
			children = append(children, node.Value)
		}
	}

	for i, child := range children {
		if err := walk(child, numQubits, numClbits, visiting, flow); err != nil {
			return fmt.Errorf("%T child[%d]: %w", node, i, err)
		}
	}

	return nil
}
