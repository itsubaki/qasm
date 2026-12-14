package ir

import (
	"fmt"
	"slices"
)

// Clone returns a deep copy of circuit, preserving shared node references and
// the distinction between nil and empty slices. A nil circuit returns nil, nil.
// Clone does not validate the circuit. It supports the IR types defined in this
// package and the scalar literal values accepted by Validate. Unsupported
// operation or expression types return an error and a nil circuit.
func Clone(circuit *Circuit) (*Circuit, error) {
	c := &cloner{
		nodes: make(map[any]any),
	}

	return cloneNode(c, circuit, func(dst, src *Circuit) error {
		qubits, err := c.wires(src.Qubits)
		if err != nil {
			return err
		}

		clbits, err := c.wires(src.Clbits)
		if err != nil {
			return err
		}

		ops, err := c.ops(src.Ops)
		if err != nil {
			return err
		}

		dst.Qubits = qubits
		dst.Clbits = clbits
		dst.Ops = ops
		return nil
	})
}

type cloner struct {
	nodes map[any]any
}

// Register before descending so both shared references and cycles are preserved.
func cloneNode[T any](c *cloner, src *T, children func(dst, src *T) error) (*T, error) {
	if src == nil {
		return nil, nil
	}

	if dst, ok := c.nodes[src]; ok {
		return dst.(*T), nil
	}

	dst := new(T)
	*dst = *src
	c.nodes[src] = dst
	if children != nil {
		if err := children(dst, src); err != nil {
			return nil, err
		}
	}

	return dst, nil
}

func cloneSlice[T any](src []T, clone func(T) (T, error)) ([]T, error) {
	if src == nil {
		return nil, nil
	}

	dst := make([]T, len(src))
	for i, item := range src {
		cloned, err := clone(item)
		if err != nil {
			return nil, err
		}

		dst[i] = cloned
	}

	return dst, nil
}

func (c *cloner) wires(src []Wire) ([]Wire, error) {
	return cloneSlice(src, func(wire Wire) (Wire, error) {
		index, err := cloneNode(c, wire.Index, nil)
		if err != nil {
			return Wire{}, err
		}

		wire.Index = index
		return wire, nil
	})
}

func (c *cloner) ops(src []Op) ([]Op, error) {
	return cloneSlice(src, c.op)
}

func (c *cloner) exprs(src []Expr) ([]Expr, error) {
	return cloneSlice(src, c.expr)
}

func (c *cloner) typ(src Type) (Type, error) {
	size, err := c.expr(src.Size)
	if err != nil {
		return Type{}, err
	}

	element, err := c.typePointer(src.Element)
	if err != nil {
		return Type{}, err
	}

	dimensions, err := c.exprs(src.Dimensions)
	if err != nil {
		return Type{}, err
	}

	rank, err := c.expr(src.Rank)
	if err != nil {
		return Type{}, err
	}

	src.Size = size
	src.Element = element
	src.Dimensions = dimensions
	src.Rank = rank
	return src, nil
}

func (c *cloner) typePointer(src *Type) (*Type, error) {
	return cloneNode(c, src, func(dst, src *Type) error {
		cloned, err := c.typ(*src)
		if err != nil {
			return err
		}

		*dst = cloned
		return nil
	})
}

func (c *cloner) op(src Op) (Op, error) {
	switch src := src.(type) {
	case nil:
		return nil, nil
	case *Gate:
		return cloneNode(c, src, func(dst, src *Gate) error {
			body, err := c.ops(src.Body)
			if err != nil {
				return err
			}

			dst.Params = slices.Clone(src.Params)
			dst.Qubits = slices.Clone(src.Qubits)
			dst.Modifiers = slices.Clone(src.Modifiers)
			dst.Body = body
			return nil
		})
	case *Measurement:
		return cloneNode(c, src, func(dst, src *Measurement) error {
			dst.Qubits = slices.Clone(src.Qubits)
			dst.Clbits = slices.Clone(src.Clbits)
			return nil
		})
	case *Reset:
		return cloneNode(c, src, func(dst, src *Reset) error {
			operand, err := c.expr(src.Operand)
			if err != nil {
				return err
			}

			dst.Qubits = slices.Clone(src.Qubits)
			dst.Operand = operand
			return nil
		})
	case *Nop:
		return cloneNode(c, src, func(dst, src *Nop) error {
			operands, err := c.exprs(src.Operands)
			if err != nil {
				return err
			}

			dst.Qubits = slices.Clone(src.Qubits)
			dst.Operands = operands
			return nil
		})
	case *Barrier:
		return cloneNode(c, src, func(dst, src *Barrier) error {
			operands, err := c.exprs(src.Operands)
			if err != nil {
				return err
			}

			dst.Qubits = slices.Clone(src.Qubits)
			dst.Operands = operands
			return nil
		})
	case *Declaration:
		return cloneNode(c, src, func(dst, src *Declaration) error {
			typ, err := c.typ(src.Type)
			if err != nil {
				return err
			}

			value, err := c.expr(src.Value)
			if err != nil {
				return err
			}

			dst.Type = typ
			dst.Value = value
			return nil
		})
	case *Alias:
		return cloneNode(c, src, func(dst, src *Alias) error {
			value, err := c.expr(src.Value)
			if err != nil {
				return err
			}

			dst.Value = value
			return nil
		})
	case *GateCall:
		return cloneNode(c, src, func(dst, src *GateCall) error {
			params, err := c.exprs(src.Params)
			if err != nil {
				return err
			}

			operands, err := c.exprs(src.Operands)
			if err != nil {
				return err
			}

			modifiers, err := cloneSlice(src.Modifiers, func(mod GateModifier) (GateModifier, error) {
				argument, err := c.expr(mod.Argument)
				if err != nil {
					return GateModifier{}, err
				}

				mod.Argument = argument
				return mod, nil
			})
			if err != nil {
				return err
			}

			duration, err := c.expr(src.Duration)
			if err != nil {
				return err
			}

			dst.Params = params
			dst.Operands = operands
			dst.Modifiers = modifiers
			dst.Duration = duration
			return nil
		})
	case *GateDefinition:
		return cloneNode(c, src, func(dst, src *GateDefinition) error {
			body, err := c.ops(src.Body)
			if err != nil {
				return err
			}

			dst.Params = slices.Clone(src.Params)
			dst.Qubits = slices.Clone(src.Qubits)
			dst.Body = body
			return nil
		})
	case *FunctionDefinition:
		return cloneNode(c, src, func(dst, src *FunctionDefinition) error {
			params, err := cloneSlice(src.Params, func(param Parameter) (Parameter, error) {
				typ, err := c.typ(param.Type)
				if err != nil {
					return Parameter{}, err
				}

				param.Type = typ
				return param, nil
			})
			if err != nil {
				return err
			}

			returnType, err := c.typePointer(src.ReturnType)
			if err != nil {
				return err
			}

			body, err := c.ops(src.Body)
			if err != nil {
				return err
			}

			dst.Params = params
			dst.ReturnType = returnType
			dst.Body = body
			return nil
		})
	case *Assignment:
		return cloneNode(c, src, func(dst, src *Assignment) error {
			target, err := c.expr(src.Target)
			if err != nil {
				return err
			}

			value, err := c.expr(src.Value)
			if err != nil {
				return err
			}

			dst.Target = target
			dst.Value = value
			return nil
		})
	case *ExpressionStatement:
		return cloneNode(c, src, func(dst, src *ExpressionStatement) error {
			expression, err := c.expr(src.Expression)
			if err != nil {
				return err
			}

			dst.Expression = expression
			return nil
		})
	case *Block:
		return cloneNode(c, src, func(dst, src *Block) error {
			body, err := c.ops(src.Body)
			if err != nil {
				return err
			}

			dst.Body = body
			return nil
		})
	case *If:
		return cloneNode(c, src, func(dst, src *If) error {
			condition, err := c.expr(src.Condition)
			if err != nil {
				return err
			}

			then, err := c.ops(src.Then)
			if err != nil {
				return err
			}

			otherwise, err := c.ops(src.Else)
			if err != nil {
				return err
			}

			dst.Condition = condition
			dst.Then = then
			dst.Else = otherwise
			return nil
		})
	case *While:
		return cloneNode(c, src, func(dst, src *While) error {
			condition, err := c.expr(src.Condition)
			if err != nil {
				return err
			}

			body, err := c.ops(src.Body)
			if err != nil {
				return err
			}

			dst.Condition = condition
			dst.Body = body
			return nil
		})
	case *For:
		return cloneNode(c, src, func(dst, src *For) error {
			typ, err := c.typ(src.Type)
			if err != nil {
				return err
			}

			iterable, err := c.expr(src.Iterable)
			if err != nil {
				return err
			}

			body, err := c.ops(src.Body)
			if err != nil {
				return err
			}

			dst.Type = typ
			dst.Iterable = iterable
			dst.Body = body
			return nil
		})
	case *Switch:
		return cloneNode(c, src, func(dst, src *Switch) error {
			value, err := c.expr(src.Value)
			if err != nil {
				return err
			}

			cases, err := cloneSlice(src.Cases, func(item SwitchCase) (SwitchCase, error) {
				values, err := c.exprs(item.Values)
				if err != nil {
					return SwitchCase{}, err
				}

				body, err := c.ops(item.Body)
				if err != nil {
					return SwitchCase{}, err
				}

				item.Values = values
				item.Body = body
				return item, nil
			})
			if err != nil {
				return err
			}

			dst.Value = value
			dst.Cases = cases
			return nil
		})
	case *Return:
		return cloneNode(c, src, func(dst, src *Return) error {
			value, err := c.expr(src.Value)
			if err != nil {
				return err
			}

			dst.Value = value
			return nil
		})
	case *Break:
		return cloneNode(c, src, nil)
	case *Continue:
		return cloneNode(c, src, nil)
	case *End:
		return cloneNode(c, src, nil)
	default:
		return nil, fmt.Errorf("ir.Clone: unsupported op %T", src)
	}
}

func (c *cloner) expr(src Expr) (Expr, error) {
	switch src := src.(type) {
	case nil:
		return nil, nil
	case *Literal:
		return cloneNode(c, src, nil)
	case *Identifier:
		return cloneNode(c, src, nil)
	case *HardwareQubit:
		return cloneNode(c, src, nil)
	case *UnaryExpr:
		return cloneNode(c, src, func(dst, src *UnaryExpr) error {
			value, err := c.expr(src.Value)
			if err != nil {
				return err
			}

			dst.Value = value
			return nil
		})
	case *BinaryExpr:
		return cloneNode(c, src, func(dst, src *BinaryExpr) error {
			left, err := c.expr(src.Left)
			if err != nil {
				return err
			}

			right, err := c.expr(src.Right)
			if err != nil {
				return err
			}

			dst.Left = left
			dst.Right = right
			return nil
		})
	case *IndexExpr:
		return cloneNode(c, src, func(dst, src *IndexExpr) error {
			value, err := c.expr(src.Value)
			if err != nil {
				return err
			}

			indices, err := c.exprs(src.Indices)
			if err != nil {
				return err
			}

			dst.Value = value
			dst.Indices = indices
			return nil
		})
	case *RangeExpr:
		return cloneNode(c, src, func(dst, src *RangeExpr) error {
			start, err := c.expr(src.Start)
			if err != nil {
				return err
			}

			step, err := c.expr(src.Step)
			if err != nil {
				return err
			}

			stop, err := c.expr(src.Stop)
			if err != nil {
				return err
			}

			dst.Start = start
			dst.Step = step
			dst.Stop = stop
			return nil
		})
	case *ArrayExpr:
		return cloneNode(c, src, func(dst, src *ArrayExpr) error {
			values, err := c.exprs(src.Values)
			if err != nil {
				return err
			}

			dst.Values = values
			return nil
		})
	case *SetExpr:
		return cloneNode(c, src, func(dst, src *SetExpr) error {
			values, err := c.exprs(src.Values)
			if err != nil {
				return err
			}

			dst.Values = values
			return nil
		})
	case *ConcatExpr:
		return cloneNode(c, src, func(dst, src *ConcatExpr) error {
			values, err := c.exprs(src.Values)
			if err != nil {
				return err
			}

			dst.Values = values
			return nil
		})
	case *CallExpr:
		return cloneNode(c, src, func(dst, src *CallExpr) error {
			args, err := c.exprs(src.Args)
			if err != nil {
				return err
			}

			dst.Args = args
			return nil
		})
	case *CastExpr:
		return cloneNode(c, src, func(dst, src *CastExpr) error {
			typ, err := c.typ(src.Type)
			if err != nil {
				return err
			}

			value, err := c.expr(src.Value)
			if err != nil {
				return err
			}

			dst.Type = typ
			dst.Value = value
			return nil
		})
	case *MeasureExpr:
		return cloneNode(c, src, func(dst, src *MeasureExpr) error {
			operand, err := c.expr(src.Operand)
			if err != nil {
				return err
			}

			dst.Operand = operand
			return nil
		})
	default:
		return nil, fmt.Errorf("ir.Clone: unsupported expr %T", src)
	}
}
