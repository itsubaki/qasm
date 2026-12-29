package svg

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/itsubaki/qasm/internal/constant"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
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
	projection *arrayRef
	readOnly   bool
	value      any
	wires      map[int]ir.Clbit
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
	r := &resolver{
		names:     make(map[string]bool),
		keepCase:  make(map[string]bool),
		display:   make(map[*ir.Gate]gateDisplay),
		qubits:    slices.Clone(circuit.Qubits),
		clbits:    slices.Clone(circuit.Clbits),
		registers: make(map[string]register),
		functions: make(map[string]functionInfo),
		hardware:  make(map[int64]ir.Qubit),
		values:    make(map[string]any),
		gates:     make(map[string]gateInfo),
	}

	for name, n := range constant.Numbers() {
		r.values[name] = n
	}

	for name, sig := range ir.BuiltinGates {
		r.gates[name] = gateInfo{
			arity:      sig.Targets,
			parameters: sig.Parameters,
		}
	}

	return r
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

			bits := runtimeOperand(initial).bits
			if known, ok := initial.([]bool); ok && op.Value != nil && !measuring && !op.Input {
				bits = bitItems(known)
			}

			r.values[op.Name] = &variable{
				value: runtimeValue{
					kind:  "bit",
					width: width,
					bits:  bits,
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
