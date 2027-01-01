package resolver

import (
	"fmt"
	"slices"

	"github.com/itsubaki/qasm/internal/value"
)

func (a *arrayValue) initialize(l limits, element runtimeValue, v any, explicit bool) error {
	if element.scalar().ScalarBit() && len(a.shape) == 1 {
		var err error
		v, err = bitRowOperand(l, v)
		if err != nil {
			return err
		}
	}

	if src, ok := v.(runtimeValue); ok && src.array != nil {
		if explicit && src.typ.Kind == "bit" {
			var err error
			src, err = src.reshapeBits(l, element, len(a.shape))
			if err != nil {
				return err
			}

			v = src
		}

		// Validate the effective element types even if no rows are present.
		if explicit {
			if err := value.CheckCast(src.typ, element.typ); err != nil {
				return err
			}
		}

		conversion := src.typ.BitConversion(element.typ)

		// Copies resolve deferred rows. Truth conversions also need the
		// current value of partially written cells, not just a write mask.
		partial := src.array.items != nil && len(src.array.writes) > 0
		if src.array.candidates != nil || conversion.Kind == value.ConversionTruth && partial {
			var err error
			src, err = src.snapshot(l, src.array.shape)
			if err != nil {
				return err
			}

			v = src
		}

		a.nonzeroRow = src.isBitArray() && src.array.retainsNonzeroRow()
		a.zero = src.array.zero
		a.view = src.array.view
		writes := src.array.writes
		unsigned := src.typ.Kind == "uint" || src.typ.Kind == "bit"
		if !a.zero && src.array.items == nil && unsigned && element.canBeInteger() {
			// Model unknown unsigned cells as zero with every source bit
			// invalidated. Widening then leaves the added high bits known.
			a.zero = true
			writes = []arrayWrite{{}}
		}

		a.writes = convertWrites(writes, conversion)
	}

	var err error
	a.items, err = element.arrayItems(l, a.shape, v, explicit, false)
	return err
}

// Keep array writes sparse. Apply the same width conversion to the
// unknown positions as to each element, without expanding untouched rows.
func convertWrites(writes []arrayWrite, conversion value.BitConversion) []arrayWrite {
	if conversion.Kind == value.ConversionPreserve {
		return slices.Clone(writes)
	}

	from, to := conversion.From, conversion.To
	var out []arrayWrite
	for _, write := range writes {
		if conversion.Kind != value.ConversionResize {
			write.bits = nil
			out = append(out, write)
			continue
		}

		mask := make(bits, from)
		if write.bits != nil {
			for i := range mask {
				mask[i] = zeroBit
			}

			for _, n := range write.bits {
				mask[n] = unknownBit
			}
		}

		write.bits = nil
		for i, b := range mask.resize(from, to, conversion.Signed) {
			if b == unknownBit {
				write.bits = append(write.bits, int64(i))
			}
		}

		if len(write.bits) != 0 {
			out = append(out, write)
		}
	}

	return out
}

// One innermost axis of scalar bits is equivalent to a bit register.
func (src runtimeValue) reshapeBits(l limits, element runtimeValue, rank int) (runtimeValue, error) {
	a := src.array
	out := &arrayValue{
		arrayWrites: &arrayWrites{},
	}

	var width int
	switch {
	case src.typ.Width == value.Unsized && len(a.shape) == rank+1:
		out.shape = a.shape[:rank]
		width = a.shape[rank]
	case src.typ.Width > 0 && len(a.shape)+1 == rank && element.typ.Kind == "bit" && element.typ.Width == value.Unsized:
		out.shape = append(slices.Clone(a.shape), src.typ.Width)
		width = value.Unsized
	default:
		return src, nil
	}

	if a.items != nil || len(a.writes) > 0 {
		shape := a.shape
		if rank > len(shape) {
			shape = out.shape
		}

		if err := l.cells(shape); err != nil {
			return runtimeValue{}, err
		}

		out.items = src.snapshotItems(nil, rank)
	} else {
		out.zero = a.zero
	}

	src.array = out
	src.typ.Width = width
	return src, nil
}

// A snapshot owns the current cells. Its source views and pending writes
// have already been applied and must not be replayed on the copy.
func (src runtimeValue) snapshot(l limits, shape []int) (runtimeValue, error) {
	if err := l.cells(shape); err != nil {
		return runtimeValue{}, err
	}

	row := *src.array
	row.shape = shape
	src.array = &row

	items := src.snapshotItems(nil, len(shape))
	src.array = &arrayValue{
		shape:       shape,
		items:       items,
		nonzeroRow:  row.retainsNonzeroRow(),
		arrayWrites: &arrayWrites{},
	}

	return src, nil
}

// Nested rows and rank-changing casts cannot reuse the source axes.
// Read the current cells, including any values made unknown by writes.
func (src runtimeValue) snapshotItems(path []int, rank int) []any {
	shape := src.array.shape
	n := shape[len(path)]
	if n < 0 {
		return nil
	}

	items := make([]any, n)
	for i := range items {
		next := append(path, i)
		switch {
		case rank == len(shape) && len(next) == rank-1 && src.typ.ScalarBit():
			items[i] = snapshotBitRow(src.bitRow(next), shape[rank-1])
		case len(next) < rank && len(next) < len(shape):
			items[i] = src.snapshotItems(next, rank)
		case rank < len(shape):
			items[i] = src.bitRow(next)
		case rank > len(shape):
			items[i] = snapshotBitRow(src.cell(next), src.typ.Width)
		default:
			items[i] = src.cell(next)
		}
	}

	return items
}

// A vector can be provably nonzero even when no individual bit is known.
func snapshotBitRow(v any, width int) any {
	row := knownBits(v)
	if row == nil {
		row = make(bits, width)
	}

	items := row.items()
	if src, ok := v.(runtimeValue); ok && src.nonzero {
		return nonzeroBitRow(items)
	}

	return items
}

// Resolve candidates as whole rows before splitting them into cells.
func bitRowOperand(l limits, v any) (any, error) {
	if src, ok := v.(runtimeValue); ok && src.isBitArray() && src.array.candidates != nil {
		if err := l.cells(src.array.shape); err != nil {
			return nil, err
		}

		v = src.bitRow(nil)
	}

	return arrayOperand(v), nil
}

func (element runtimeValue) nestedItems(l limits, shape []int, v any, explicit bool) (any, error) {
	row, nonzero := v.(nonzeroBitRow)
	if nonzero {
		v = []any(row)
	}

	if len(shape) == 1 && element.scalar().ScalarBit() {
		var err error
		v, err = bitRowOperand(l, v)
		if err != nil {
			return nil, err
		}

		if src, ok := v.(runtimeValue); ok && src.isBitArray() {
			nonzero = src.array.retainsNonzeroRow()
		}
	} else {
		nonzero = false
	}

	items, err := element.arrayItems(l, shape, v, explicit, true)
	if err != nil {
		return nil, err
	}

	if nonzero {
		return nonzeroBitRow(items), nil
	}

	return items, nil
}

// Convert each leaf using the declared element type. Check every row, not
// just the first, and copy values when initializing from another array.
func (element runtimeValue) arrayItems(l limits, shape []int, v any, explicit, nested bool) ([]any, error) {
	items, ok := v.([]any)
	if src, typed := v.(runtimeValue); typed && src.array != nil {
		if !explicit && !element.matchesElement(src) {
			return nil, fmt.Errorf("array element type or width mismatch")
		}

		if len(src.array.shape) != len(shape) {
			return nil, fmt.Errorf("array rank mismatch: got=%d, want=%d", len(src.array.shape), len(shape))
		}

		for i, n := range src.array.shape {
			if shape[i] == value.Unsized {
				shape[i] = n
			}

			if n >= 0 && n != shape[i] {
				return nil, fmt.Errorf("array size mismatch: got=%d, want=%d", n, shape[i])
			}
		}

		items, ok = src.array.items, true
		// Nested rows lose their shape metadata when stored as slices.
		// Materialize unknown cells too, so a later copy retains the row width.
		needsSnapshot := items == nil || src.array.candidates != nil || src.array.zero || len(src.array.writes) > 0
		if nested && needsSnapshot && !slices.Contains(shape, value.Unsized) {
			copy, err := src.snapshot(l, shape)
			if err != nil {
				return nil, err
			}

			items = copy.array.items
		}

		if items == nil {
			if !slices.Contains(shape, 0) {
				src.array = nil
				if _, err := element.convert(src); err != nil {
					return nil, err
				}
			}

			return nil, nil
		}
	}

	if !ok || len(shape) == 0 {
		return nil, fmt.Errorf("expected array initializer")
	}

	if shape[0] == value.Unsized {
		shape[0] = len(items)
	}

	if len(items) != shape[0] {
		return nil, fmt.Errorf("array size mismatch: got=%d, want=%d", len(items), shape[0])
	}

	out := make([]any, len(items))
	for i, item := range items {
		var err error
		if len(shape) > 1 {
			out[i], err = element.nestedItems(l, shape[1:], item, explicit)
		} else {
			if _, ok := item.([]any); ok {
				return nil, fmt.Errorf("expected scalar array element")
			}

			out[i], err = element.convert(item)
		}

		if err != nil {
			return nil, fmt.Errorf("array[%d]: %w", i, err)
		}
	}

	return out, nil
}
