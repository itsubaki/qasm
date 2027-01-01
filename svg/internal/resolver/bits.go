package resolver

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

// A value may be nonzero even if no single bit is set in every candidate.
type knownValue struct {
	bits    bits
	nonzero nonzeroSet
}

// Each candidate lists positions known to be one together. Every candidate
// must retain at least one such position. For example, 001 and 110 still
// prove nonzero after dropping the high bit, but not after dropping the low bit.
// nil means unknown. An empty non-nil set is a nonzero scalar without an encoding.
type nonzeroSet [][]int

// The receiver belongs to the candidate scan. Deduplicate repeated rows
// so nested selections do not multiply identical alternatives.
func (set nonzeroSet) merge(other nonzeroSet) nonzeroSet {
	if other == nil {
		return nil
	}

	if len(set) == 0 || len(other) == 0 {
		return nonzeroSet{}
	}

	for _, candidate := range other {
		if !slices.ContainsFunc(set, func(prev []int) bool {
			return slices.Equal(prev, candidate)
		}) {
			set = append(set, candidate)
		}
	}

	return set
}

// Remap positions without mutating the candidates shared by other views.
// A negative result discards that position.
func (set nonzeroSet) remap(position func(int) int) nonzeroSet {
	if len(set) == 0 {
		return nil
	}

	out := make(nonzeroSet, len(set))
	for i, candidate := range set {
		for _, j := range candidate {
			if n := position(j); n >= 0 {
				out[i] = append(out[i], n)
			}
		}

		if len(out[i]) == 0 {
			return nil
		}
	}

	return out
}

func (set nonzeroSet) selectPositions(width int, source func(int) int) nonzeroSet {
	if len(set) == 0 {
		return nil
	}

	// A repeated index cannot stand in for an omitted bit.
	selected := make(map[int]int, width)
	for i := range width {
		selected[source(i)] = i
	}

	return set.remap(func(i int) int {
		if n, ok := selected[i]; ok {
			return n
		}

		return -1
	})
}

func (set nonzeroSet) offset(width, delta int) nonzeroSet {
	return set.remap(func(i int) int {
		if i+delta >= width {
			return -1
		}

		return i + delta
	})
}

func (set nonzeroSet) afterWrite(indices []int64) nonzeroSet {
	return set.remap(func(i int) int {
		if slices.Contains(indices, int64(i)) {
			return -1
		}

		return i
	})
}

func knowledge(v any) knownValue {
	if src, ok := v.(runtimeValue); ok {
		return src.knownValue
	}

	k := knownValue{bits: knownBits(v)}
	if k.bits == nil {
		if b, err := value.Boolean(v); err == nil && b {
			k.nonzero = nonzeroSet{}
		}
	}

	return k
}

func (k knownValue) isNonzero() bool {
	return k.nonzero != nil || k.bits.nonzero()
}

// Merge candidate guarantees before intersecting their individual bits.
func (k knownValue) positions() nonzeroSet {
	if k.nonzero != nil || !k.bits.nonzero() {
		return k.nonzero
	}

	var ones []int
	for i, b := range k.bits {
		if b == oneBit {
			ones = append(ones, i)
		}
	}

	return nonzeroSet{ones}
}

func (k knownValue) resize(from, to int, signed bool) knownValue {
	out := knownValue{bits: k.bits.resize(from, to, signed)}
	switch {
	case from <= 0 || to <= 0:
		return out
	case from == to || len(k.nonzero) == 0 && to > from:
		out.nonzero = k.nonzero
	default:
		out.nonzero = k.nonzero.offset(to, to-from)
	}

	return out
}

func (k knownValue) pack() any {
	out := k.bits.pack()
	if v, ok := out.(runtimeValue); ok {
		v.nonzero = k.nonzero
		return v
	}

	return out
}

func (set nonzeroSet) masked(op string, mask bits) nonzeroSet {
	if op == "|" {
		return set
	}

	return set.remap(func(i int) int {
		if op == "&" && mask.at(i) == oneBit || op == "^" && mask.at(i) == zeroBit {
			return i
		}

		return -1
	})
}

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
			knownValue: knownValue{
				bits: b,
			},
		}
	}

	out := make([]bool, len(b))
	for i, item := range b {
		out[i] = item == oneBit
	}

	return out
}

func (k knownValue) selectBits(indices []int64, multiple bool) any {
	if !multiple {
		return k.bits[indices[0]].scalar()
	}

	out := knownValue{
		bits: selectIndices(k.bits, indices),
		nonzero: k.nonzero.selectPositions(len(indices), func(i int) int {
			return int(indices[i])
		}),
	}

	return out.pack()
}

// Never invalidate a copy that was made before the write.
func (v runtimeValue) withoutBits(indices []int64) runtimeValue {
	if indices == nil || v.bits == nil {
		v.nonzero = nil
		v.bits = nil
		return v
	}

	v.nonzero = v.nonzero.afterWrite(indices)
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
