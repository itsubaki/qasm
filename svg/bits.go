package svg

import (
	"slices"

	"github.com/itsubaki/qasm/internal/value"
)

// The zero value represents a bit whose value depends on execution.
// A nil slice represents a word with no known bits.
type bit uint8

const (
	unknownBit bit = iota
	zeroBit
	oneBit
)

type bits []bit

func knownBit(b bool) bit {
	if b {
		return oneBit
	}

	return zeroBit
}

func knownBits(v any) bits {
	switch src := v.(type) {
	case runtimeValue:
		return src.bits
	case value.Bit:
		return bits{knownBit(bool(src))}
	case bool:
		return bits{knownBit(src)}
	case []bool:
		return bitItems(src)
	}

	src := runtimeOperand(v)
	width := src.scalar().IntegerWidth()
	if src.typ.Kind == "angle" {
		width = src.typ.Width
	}

	if width <= 0 {
		return nil
	}

	encoded, err := value.Cast(v, "bit", width)
	if err != nil {
		return nil
	}

	return bitItems(encoded.([]bool))
}

func bitItems(src []bool) bits {
	out := make(bits, len(src))
	for i, b := range src {
		out[i] = knownBit(b)
	}

	return out
}

func (b bit) scalar() any {
	if b == unknownBit {
		return runtimeScalar("bit", value.Unsized)
	}

	return value.Bit(b == oneBit)
}

func (b bits) items() []any {
	if b == nil {
		return nil
	}

	items := make([]any, len(b))
	for i, item := range b {
		items[i] = item.scalar()
	}

	return items
}

func (b bits) pack() any {
	if slices.Contains(b, unknownBit) {
		return runtimeValue{
			typ: value.Type{
				Kind:  "bit",
				Width: len(b),
			},
			bits: b,
		}
	}

	out := make([]bool, len(b))
	for i, item := range b {
		out[i] = item == oneBit
	}

	return out
}

func (b bits) selectBits(indices []int64, multiple bool) any {
	if !multiple {
		return b[indices[0]].scalar()
	}

	return selectIndices(b, indices).pack()
}

// Never invalidate a copy that was made before the write.
func (v runtimeValue) withoutBits(indices []int64) runtimeValue {
	v.nonzero = false
	if indices == nil || v.bits == nil {
		v.bits = nil
		return v
	}

	v.bits = slices.Clone(v.bits)
	for _, i := range indices {
		v.bits[i] = unknownBit
	}

	return v
}

// Preserve low bits and extend according to the source signedness.
// Unknown sign bits stay unknown in every extended position.
func (b bits) resize(from, width int, signed bool) bits {
	if from <= 0 || width <= 0 {
		return nil
	}

	if width <= from {
		if b == nil {
			return nil
		}

		return b[from-width:]
	}

	out := make(bits, width)
	fill := zeroBit
	if signed {
		fill = b.at(0)
	}

	for i := range width - from {
		out[i] = fill
	}

	copy(out[width-from:], b)
	return out
}

// A single known one proves a word is nonzero, even after a partial write.
func (b bits) nonzero() bool {
	return slices.Contains(b, oneBit)
}

// Compare only materialized candidates. The receiver is a private copy.
func (b bits) intersect(other bits) {
	for i := range b {
		if b[i] != other.at(i) {
			b[i] = unknownBit
		}
	}
}

func (v runtimeValue) resolveBits() (any, error) {
	if v.bits == nil || slices.Contains(v.bits, unknownBit) {
		return v, nil
	}

	if v.typ.Kind == "bool" {
		return v.bits[0] == oneBit, nil
	}

	if v.scalar().ScalarBit() {
		return v.bits[0].scalar(), nil
	}

	encoded := v.bits.pack()
	if v.isBitVector() {
		return encoded, nil
	}

	return value.CastOperand(encoded, v.typ.Kind, v.typ.Width)
}

func (b bits) invert() bits {
	out := slices.Clone(b)
	for i, item := range out {
		switch item {
		case oneBit:
			out[i] = zeroBit
		case zeroBit:
			out[i] = oneBit
		}
	}

	return out
}

func (b bits) at(i int) bit {
	if b == nil {
		return unknownBit
	}

	return b[i]
}

func (x bit) binary(op string, y bit) bit {
	switch op {
	case "&":
		if x == zeroBit || y == zeroBit {
			return zeroBit
		}

		if x == oneBit && y == oneBit {
			return oneBit
		}
	case "|":
		if x == oneBit || y == oneBit {
			return oneBit
		}

		if x == zeroBit && y == zeroBit {
			return zeroBit
		}
	case "^":
		if x != unknownBit && y != unknownBit {
			return knownBit(x != y)
		}
	}

	return unknownBit
}

// Shifts discard bits outside the word. Only signed right shifts extend
// the sign bit, which may itself be unknown.
func (b bits) shift(width int, count uint64, left, signed bool) bits {
	out := make(bits, width)
	n := int(min(count, uint64(width)))
	fill := zeroBit
	if !left && signed && width > 0 {
		fill = b.at(0)
	}

	for i := range out {
		switch {
		case left && i < width-n:
			out[i] = b.at(i + n)
		case !left && i >= n:
			out[i] = b.at(i - n)
		default:
			out[i] = fill
		}
	}

	return out
}
