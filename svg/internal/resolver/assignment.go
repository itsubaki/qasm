package resolver

import (
	"fmt"
	"slices"
	"strings"

	"github.com/itsubaki/qasm/internal/eval"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

type destination struct {
	binding      *variable
	typ          runtimeValue
	path         []int
	positions    []int64
	left         any
	preserveOnes bool // OR with a measurement cannot clear a set bit.
}

func (r *resolver) assign(op *ir.Assignment) error {
	target := func(expr ir.Expr) (destination, error) {
		return r.destination(expr, op.Operator != "=")
	}

	return eval.Assign(op.Target, op.Value, target, func(expr ir.Expr, dst destination) (any, error) {
		rhs, err := r.eval(expr)
		if err != nil {
			return nil, err
		}

		if op.Operator != "=" {
			return binary(strings.TrimSuffix(op.Operator, "="), dst.left, readBits(rhs))
		}

		return rhs, nil
	}, r.store)
}

func (r *resolver) writable(name string) (*variable, error) {
	v, ok := r.values[name].(*variable)
	if !ok || v.readOnly {
		return nil, fmt.Errorf("cannot assign to %q", name)
	}

	return v, nil
}

func (r *resolver) destination(expr ir.Expr, read bool) (destination, error) {
	var dst destination
	base, chain := indexChain(expr)
	name, ok := base.(*ir.Identifier)
	if !ok {
		return dst, fmt.Errorf("invalid assignment target")
	}

	v, err := r.writable(name.Name)
	if err != nil {
		return dst, err
	}

	dst.binding = v
	dst.typ = v.declared
	if src, ok := v.value.(runtimeValue); ok && src.array != nil {
		if len(chain) == 0 {
			dst.typ = src
			if read {
				dst.left = readBits(src)
			}
			return dst, nil
		}

		shape := src.array.shape
		for len(shape) > 0 && len(chain) > 0 {
			axes, remaining, err := r.arraySelections(shape, chain[0].Indices)
			if err != nil {
				return dst, err
			}

			for _, axis := range axes {
				if axis.Step != 0 || axis.Count != 1 {
					return dst, fmt.Errorf("array assignment requires static scalar indices")
				}

				dst.path = append(dst.path, int(axis.Start))
			}

			shape = remaining
			chain = chain[1:]
		}

		if len(shape) != 0 {
			return dst, fmt.Errorf("array assignment requires a full element index")
		}

		dst.typ = runtimeValue{
			typ: src.typ,
		}
	}

	if len(chain) == 0 {
		if read {
			dst.left = readBits(dst.current())
		}

		return dst, nil
	}

	typ := dst.typ
	if typ.typ.Kind == "angle" && typ.typ.Width == value.Unsized {
		typ.typ.Width = value.DefaultAngleWidth
	}

	if !typ.isWord() && !typ.isBitVector() || typ.typ.DynamicWidth {
		return dst, fmt.Errorf("cannot index assignment target %q", name.Name)
	}

	var ref arrayRef
	_, multiple, err := r.bitOffsets(&ref, typ, chain, false)
	if err != nil {
		return dst, err
	}

	seen := make(map[int64]bool)
	for _, i := range ref.bits {
		if seen[i] {
			return dst, fmt.Errorf("duplicate assignment target %d", i)
		}

		seen[i] = true
	}

	dst.positions = ref.bits
	dst.typ = runtimeScalar("bit", value.Unsized)
	if multiple {
		dst.typ = runtimeVector(len(ref.bits))
	}

	if !read {
		return dst, nil
	}

	k := knowledge(dst.current())
	if k.bits == nil {
		k.bits = make(bits, typ.typ.Width)
	}

	dst.left = k.selectBits(ref.bits, multiple)
	return dst, nil
}

func (dst destination) current() any {
	if dst.path != nil {
		return dst.binding.value.(runtimeValue).cell(dst.path)
	}

	return dst.binding.load()
}

func (r *resolver) store(dst destination, rhs any) error {
	v := dst.binding
	if a := dst.typ.array; a != nil {
		out := &arrayValue{
			shape:       slices.Clone(a.shape),
			arrayWrites: &arrayWrites{},
		}

		element := runtimeValue{
			typ: dst.typ.typ,
		}

		if err := out.initialize(r.limits, element, rhs, false); err != nil {
			return err
		}

		element.array = out
		v.substituted = true
		v.value = element
		return nil
	}

	converted, err := dst.typ.convert(rhs)
	if err != nil {
		return err
	}

	if dst.positions != nil {
		// The RHS may have changed other bits. Merge into the current word.
		current := dst.current()
		word := runtimeOperand(current)
		word.bits = slices.Clone(knownBits(current))
		if !dst.preserveOnes {
			word.nonzero = word.nonzero.afterWrite(dst.positions)
		}

		if word.bits == nil {
			word.bits = make(bits, word.typ.Width)
		}

		incoming := knownBits(converted)
		for i, pos := range dst.positions {
			word.bits[pos] = incoming.at(i)
		}

		converted, err = word.resolveBits()
		if err != nil {
			return err
		}
	}

	if dst.path != nil {
		src := v.value.(runtimeValue)
		a := src.array
		if a.items == nil || len(a.writes) > 0 || a.view != nil {
			src, err = src.snapshot(r.limits, a.shape)
			if err != nil {
				return err
			}

			v.value = src
		}

		items := src.array.items
		last := dst.path[len(dst.path)-1]
		for _, i := range dst.path[:len(dst.path)-1] {
			row, set := rowCells(items[i])
			if !dst.preserveOnes && set != nil {
				items[i] = bitRowItems(row, set.afterWrite([]int64{int64(last)}))
			}

			items = row
		}

		if !dst.preserveOnes && src.array.nonzeroRow != nil {
			src.array.nonzeroRow = src.array.nonzeroRow.afterWrite([]int64{int64(last)})
		}

		items[last] = converted
		v.substituted = true
		return nil
	}

	v.value = converted
	v.substituted = true
	return nil
}
