package lowering

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/itsubaki/qasm/angle"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/value"
)

func (l *lowerer) expr(expr ir.Expr) (any, error) {
	if err := l.budget.use(1); err != nil {
		return nil, err
	}

	switch expr := expr.(type) {
	case *ir.Literal:
		if expr.Kind == "" {
			return expr.Value, nil
		}

		if expr.Kind != "bitstring" {
			return nil, fmt.Errorf("literal %q: %w", expr.Kind, ErrNotStatic)
		}

		var bits []bool
		for _, char := range strings.Trim(expr.Value.(string), "\"") {
			switch char {
			case '0', '1':
				bits = append(bits, char == '1')
			case '_':
			default:
				return nil, fmt.Errorf("invalid bitstring %q", expr.Value)
			}
		}

		return bits, nil
	case *ir.Identifier:
		b, ok := l.env.get(expr.Name)
		if !ok {
			return nil, fmt.Errorf("undefined identifier %q", expr.Name)
		}

		if reg, ok := b.value.(register); ok && reg.clbits != nil {
			return nil, fmt.Errorf("classical register read %q: %w", expr.Name, ErrNotStatic)
		}

		return b.value, nil
	case *ir.HardwareQubit, *ir.ConcatExpr:
		return l.quantum(expr)
	case *ir.IndexExpr:
		v, err := l.expr(expr.Value)
		if err != nil {
			return nil, err
		}

		if reg, ok := v.(register); ok {
			return l.indexRegister(reg, expr.Indices)
		}

		bits, ok := v.([]bool)
		if !ok || len(expr.Indices) != 1 {
			return nil, fmt.Errorf("indexed expression: %w", ErrNotStatic)
		}

		indices, multiple, err := l.indices(expr.Indices[0], len(bits))
		if err != nil {
			return nil, err
		}

		if !multiple {
			return bits[indices[0]], nil
		}

		out := make([]bool, len(indices))
		for i, index := range indices {
			out[i] = bits[index]
		}

		return out, nil
	case *ir.UnaryExpr:
		v, err := l.expr(expr.Value)
		if err != nil {
			return nil, err
		}

		if phase, ok := v.(*angle.Angle); ok {
			switch expr.Operator {
			case "+":
				return phase, nil
			case "-":
				return phase.Neg(), nil
			}

			v = phase.Radian()
		}

		operand := value.New(v)
		operations := map[string]func() (*value.Value, error){"+": operand.Positive, "-": operand.Negative, "!": operand.BoolNot, "~": operand.BitNot}
		result, err := operations[expr.Operator]()
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case *ir.BinaryExpr:
		left, err := l.expr(expr.Left)
		if err != nil {
			return nil, err
		}

		if expr.Operator == "&&" || expr.Operator == "||" {
			condition, err := boolean(left)
			if err != nil {
				return nil, err
			}

			if expr.Operator == "&&" && !condition || expr.Operator == "||" && condition {
				return condition, nil
			}
		}

		right, err := l.expr(expr.Right)
		if err != nil {
			return nil, err
		}

		return binary(left, right, expr.Operator)
	case *ir.CastExpr:
		v, err := l.expr(expr.Value)
		if err != nil {
			return nil, err
		}

		return l.cast(v, expr.Type)
	case *ir.CallExpr:
		return l.call(expr)
	case *ir.SetExpr:
		return l.values(expr.Values)
	default:
		return nil, fmt.Errorf("expression %T: %w", expr, ErrNotStatic)
	}
}

func (l *lowerer) values(exprs []ir.Expr) ([]any, error) {
	values := make([]any, len(exprs))
	for i, expr := range exprs {
		v, err := l.expr(expr)
		if err != nil {
			return nil, err
		}

		values[i] = v
	}

	return values, nil
}

func (l *lowerer) condition(expr ir.Expr) (bool, error) {
	v, err := l.expr(expr)
	if err != nil {
		return false, err
	}

	return boolean(v)
}

type returned struct{ value any }

func (*returned) Error() string { return "return" }

func (l *lowerer) call(expr *ir.CallExpr) (any, error) {
	if b, ok := l.env.get(expr.Name); ok {
		def, ok := b.value.(*definition)
		if !ok || def.function == nil {
			return nil, fmt.Errorf("%q is not a function", expr.Name)
		}

		if l.depth >= 256 {
			return nil, fmt.Errorf("function recursion limit exceeded: %w", ErrNotStatic)
		}

		if len(expr.Args) != len(def.function.Params) {
			return nil, fmt.Errorf("%q argument count mismatch", expr.Name)
		}

		args, err := l.values(expr.Args)
		if err != nil {
			return nil, err
		}

		child := l.enclosed()
		child.env.outer = def.env
		child.depth++

		for i, param := range def.function.Params {
			v := args[i]
			typ := param.Type
			if typ.Kind == "qubit" {
				reg, ok := v.(register)
				if !ok || reg.qubits == nil || reg.owner != l.out {
					return nil, fmt.Errorf("%q requires quantum argument", param.Name)
				}

				if typ.Size == nil {
					if reg.array || len(reg.qubits) != 1 {
						return nil, fmt.Errorf("expected scalar qubit")
					}
				} else {
					n, err := child.size(typ.Size)
					if err != nil {
						return nil, err
					}
					if !reg.array || len(reg.qubits) != n {
						return nil, fmt.Errorf("qubit array size mismatch")
					}
				}
			} else {
				if typ.Kind == "array" || typ.Kind == "bit" {
					return nil, fmt.Errorf("parameter type %q: %w", typ.Kind, ErrNotStatic)
				}

				if typ.Size != nil {
					n, err := child.size(typ.Size)
					if err != nil {
						return nil, err
					}
					typ.Size = &ir.Literal{Value: int64(n)}
				}

				converted, err := child.cast(v, typ)
				if err != nil {
					return nil, err
				}

				v = converted
			}

			child.env.symbols[param.Name] = &binding{value: v, typ: typ, constant: typ.Kind == "qubit" || typ.ReadOnly}
		}

		runErr := child.run(def.function.Body)
		var ret *returned
		if errors.As(runErr, &ret) {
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

		if runErr != nil {
			return nil, runErr
		}

		if def.function.ReturnType != nil {
			return nil, fmt.Errorf("function %q did not return a value", expr.Name)
		}

		return nil, nil
	}

	args, err := l.values(expr.Args)
	if err != nil {
		return nil, err
	}

	if expr.Name == "mod" {
		if len(args) != 2 {
			return nil, fmt.Errorf("mod expects two arguments")
		}
		_, leftFloat := args[0].(float64)
		_, rightFloat := args[1].(float64)
		if !leftFloat && !rightFloat {
			return binary(args[0], args[1], "%")
		}

		a, err := number(args[0])
		if err != nil {
			return nil, err
		}

		b, err := number(args[1])
		if err != nil {
			return nil, err
		}

		return finite(math.Mod(a, b))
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

	return finite(function(n))
}

func finite(n float64) (float64, error) {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, fmt.Errorf("non-finite number")
	}

	return n, nil
}
