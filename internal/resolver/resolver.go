package resolver

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/itsubaki/qasm/internal/constant"
	"github.com/itsubaki/qasm/internal/exprtext"
	"github.com/itsubaki/qasm/internal/semantic"
	"github.com/itsubaki/qasm/ir"
)

type bindings map[string]any

type register struct {
	qubits []ir.Qubit
	clbits []ir.Clbit
	array  bool
}

func (reg register) size() int {
	return len(reg.qubits) + len(reg.clbits)
}

type functionInfo struct {
	*ir.FunctionDefinition
	pure      ir.Expr
	flow      flow
	callFlow  flow
	values    bindings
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
	declared    runtimeValue
	substituted bool
	label       string
	projection  *arraySource
	readOnly    bool
	value       any
	wires       map[int]ir.Clbit
}

type resolver struct {
	out       Result
	registers map[string]register
	values    bindings
	functions map[string]functionInfo
	gates     map[string]gateInfo
	hardware  map[int64]ir.Qubit
	calls     int
	loopDepth int
	limits    limits
	labels    exprtext.Values
	wireNames map[string]int
}

func newResolver() *resolver {
	r := &resolver{
		limits: limits{
			max: DefaultMaxExpansion,
		},
		out: Result{
			Names:    make(map[string]bool),
			KeepCase: make(map[string]bool),
			Display:  make(map[*ir.Gate]GateDisplay),
		},
		wireNames: make(map[string]int),
		registers: make(map[string]register),
		functions: make(map[string]functionInfo),
		hardware:  make(map[int64]ir.Qubit),
		values:    make(bindings),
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
		r.labels = nil
		err := r.operation(op)
		if limit := r.operations(0); limit != nil {
			return limit
		}

		if limit := r.wires(0); limit != nil {
			return limit
		}

		if err != nil {
			if err == errBreak || err == errContinue {
				return err
			}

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
		r.out.Names[op.Name] = true
		if (op.Name == "p" || op.Name == "x") && !isPhasePrimitive(op) {
			r.out.KeepCase[strings.ToUpper(op.Name)] = true
		}

		info := r.gateInfo(op)
		info.parameters = len(op.Params)
		r.gates[op.Name] = info
		return nil
	case *ir.FunctionDefinition:
		r.out.Names[op.Name] = true

		// Mark recursive calls as opaque while analyzing the definition.
		r.functions[op.Name] = functionInfo{FunctionDefinition: op}
		r.functions[op.Name] = r.functionInfo(op)
		return nil
	case *ir.GateCall:
		r.out.Names[op.Name] = true
		return r.gateCall(op)
	case *ir.Gate:
		r.out.Names[op.Name] = true
		if err := checkResolvedGate(op); err != nil {
			return err
		}

		return r.gate(op, nil)
	case *ir.Measurement:
		return r.measurement(op.Qubits, op.Clbits)
	case *ir.Reset:
		qubits := op.Qubits
		if op.Operand != nil {
			reg, err := r.quantum(op.Operand)
			if err != nil {
				return err
			}
			qubits = reg.qubits
		}

		if err := semantic.UniqueQubits(qubits); err != nil {
			return err
		}

		for _, id := range qubits {
			r.out.Ops = append(r.out.Ops, &ir.Reset{
				Qubits: []ir.Qubit{id},
			})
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
			for i := range r.out.Qubits {
				qubits = append(qubits, ir.Qubit(i))
			}
		}

		if len(qubits) > 0 {
			if err := semantic.UniqueQubits(qubits); err != nil {
				return err
			}

			r.out.Ops = append(r.out.Ops, &ir.Barrier{
				Qubits: qubits,
			})
		}

		return nil
	case *ir.Alias:
		reg, err := r.quantum(op.Value)
		if err != nil {
			return err
		}

		if err := semantic.UniqueQubits(reg.qubits); err != nil {
			return err
		}

		delete(r.values, op.Name)
		r.registers[op.Name] = reg
		return nil
	case *ir.Assignment:
		if measure, ok := op.Value.(*ir.MeasureExpr); ok {
			// Compound assignments use the same wires. Conservatively
			// invalidate the selected bits after the measurement.
			return r.measure(measure, op.Target)
		}

		return r.assign(op)
	case *ir.ExpressionStatement:
		switch expr := op.Expression.(type) {
		case *ir.MeasureExpr:
			return r.measure(expr, nil)
		case *ir.CallExpr:
			_, err := r.call(expr, false)
			return err
		default:
			return fmt.Errorf("unsupported circuit expression %T", expr)
		}
	case *ir.Block:
		return r.block(op.Body, "", nil)
	case *ir.If:
		return r.branch(op)
	case *ir.Switch:
		return r.switchBlock(op)
	case *ir.While:
		return fmt.Errorf("while loops cannot be statically expanded")
	case *ir.For:
		return r.forLoop(op)
	case *ir.Break:
		return errBreak
	case *ir.Continue:
		return errContinue
	case *ir.End:
		return errEnd
	default:
		return fmt.Errorf("unsupported circuit operation %T", op)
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

		return r.writeMeasurement(bits, reg)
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

		if err := r.wires(int(n)); err != nil {
			return err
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

	var declared runtimeValue
	switch typ.Kind {
	case "int", "uint", "float", "angle", "bool", "bit":
		declared, err = r.scalarType(typ)
		if err != nil {
			return err
		}

		v, err := declared.convert(initial)
		if err != nil {
			return err
		}

		initial = v
	}

	if typ.Kind != "qubit" && typ.Kind != "bit" {
		delete(r.registers, op.Name)
		if !op.Constant {
			var label string
			if r.loopDepth > 0 && op.Value != nil && typ.Kind != "array" && !isStatic(initial) {
				label = r.labels.Text(&ir.CastExpr{
					Type:  typ,
					Value: op.Value,
				})
			}

			initial = &variable{
				label:       label,
				value:       initial,
				substituted: r.loopDepth > 0,
				declared:    declared,
				readOnly:    op.Input,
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
			if op.Value == nil || measuring || op.Input {
				initial = runtimeOperand(initial)
			}

			r.values[op.Name] = &variable{
				value:       initial,
				substituted: r.loopDepth > 0,
				declared:    declared,
				readOnly:    op.Input,
			}
		}
	}

	wireName := op.Name
	if typ.Kind == "bit" {
		wireName = r.wireName(op.Name)
		if v, ok := r.values[op.Name].(*variable); ok && wireName != op.Name {
			v.label = wireName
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
			qubits = append(qubits, ir.Qubit(len(r.out.Qubits)))
			r.out.Qubits = append(r.out.Qubits, ir.Wire{
				Name:  op.Name,
				Index: index,
			})

			continue
		}

		clbits = append(clbits, ir.Clbit(len(r.out.Clbits)))
		r.out.Clbits = append(r.out.Clbits, ir.Wire{
			Name:  wireName,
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
