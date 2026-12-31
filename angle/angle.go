package angle

import (
	"cmp"
	"fmt"
	"math"
)

type Angle struct {
	Bits uint
	K    uint
}

// New converts radians to an angle, rounding halfway cases up after normalization.
func New(bits uint, radian float64) *Angle {
	k := math.Ldexp(Mod2Pi(radian)/(2*math.Pi), int(bits))
	rounded := math.Round(k)
	if rounded == math.Ldexp(1, int(bits)) {
		rounded = 0
	}

	return FromK(bits, uint(rounded))
}

func (a *Angle) Radian() float64 {
	return 2 * math.Pi * math.Ldexp(float64(a.K), -int(a.Bits))
}

// BitString returns the binary encoding padded to the angle's width.
func (a *Angle) BitString() string {
	return fmt.Sprintf("%0*b", a.Bits, a.K)
}

func (a *Angle) String() string {
	return fmt.Sprintf("%v(%d,%s)", a.Radian(), a.K, a.BitString())
}

func Mod2Pi(radian float64) float64 {
	mod := math.Mod(radian, 2*math.Pi)
	if mod < 0 {
		mod += 2 * math.Pi
	}

	return mod
}

// FromK keeps the low width bits without converting through radians.
func FromK(width, k uint) *Angle {
	k &= (1 << width) - 1
	return &Angle{
		Bits: width,
		K:    k,
	}
}

func (a *Angle) aligned(b *Angle) (width, x, y uint) {
	width = max(a.Bits, b.Bits)
	return width, a.scaledK(width), b.scaledK(width)
}

// Add returns the sum at the wider operand's precision.
func (a *Angle) Add(b *Angle) *Angle {
	width, x, y := a.aligned(b)
	return FromK(width, x+y)
}

// Sub returns the difference at the wider operand's precision.
func (a *Angle) Sub(b *Angle) *Angle {
	width, x, y := a.aligned(b)
	return FromK(width, x-y)
}

// Neg returns the additive inverse of a modulo one turn.
func (a *Angle) Neg() *Angle {
	return FromK(a.Bits, -a.K)
}

// MulInt returns n times a modulo one turn.
func (a *Angle) MulInt(n int) *Angle {
	return FromK(a.Bits, a.K*uint(n))
}

// Div returns the integer quotient of two angles.
func (a *Angle) Div(b *Angle) (uint, error) {
	_, x, y := a.aligned(b)
	if y == 0 {
		return 0, fmt.Errorf("division by zero")
	}

	return x / y, nil
}

// DivUint divides a by n, rounding down at a's precision.
func (a *Angle) DivUint(n uint) (*Angle, error) {
	if n == 0 {
		return nil, fmt.Errorf("division by zero")
	}

	return FromK(a.Bits, a.K/n), nil
}

// Cmp returns -1, 0, or 1 when a is less than, equal to, or greater than b.
func (a *Angle) Cmp(b *Angle) int {
	_, x, y := a.aligned(b)
	return cmp.Compare(x, y)
}

func (a *Angle) checkWidth(b *Angle) error {
	if a.Bits != b.Bits {
		return fmt.Errorf("angle width mismatch: %d and %d", a.Bits, b.Bits)
	}

	return nil
}

// And applies bitwise AND to angles of equal width.
func (a *Angle) And(b *Angle) (*Angle, error) {
	if err := a.checkWidth(b); err != nil {
		return nil, err
	}

	return FromK(a.Bits, a.K&b.K), nil
}

// Or applies bitwise OR to angles of equal width.
func (a *Angle) Or(b *Angle) (*Angle, error) {
	if err := a.checkWidth(b); err != nil {
		return nil, err
	}

	return FromK(a.Bits, a.K|b.K), nil
}

// Xor applies bitwise XOR to angles of equal width.
func (a *Angle) Xor(b *Angle) (*Angle, error) {
	if err := a.checkWidth(b); err != nil {
		return nil, err
	}

	return FromK(a.Bits, a.K^b.K), nil
}

// Not flips every bit of a.
func (a *Angle) Not() *Angle {
	return FromK(a.Bits, ^a.K)
}

// ShiftLeft shifts the encoding left within a's width.
func (a *Angle) ShiftLeft(n uint64) *Angle {
	return FromK(a.Bits, a.K<<n)
}

// ShiftRight shifts the encoding right within a's width.
func (a *Angle) ShiftRight(n uint64) *Angle {
	return FromK(a.Bits, a.K>>n)
}

// Resize returns a at the requested width. When narrowing, it rounds ties
// to even, whereas New rounds ties up.
func (a *Angle) Resize(bits uint) *Angle {
	if bits == a.Bits {
		return a
	}

	return FromK(bits, a.scaledK(bits))
}

func (a *Angle) scaledK(bits uint) uint {
	if bits >= a.Bits {
		return a.K << (bits - a.Bits)
	}

	shift := a.Bits - bits
	k := a.K >> shift
	rest := a.K - (k << shift)
	half := uint(1) << (shift - 1)
	if rest > half || rest == half && k&1 != 0 {
		k++
	}

	return k
}

// FromBools decodes 1 to 64 bits, most significant bit first.
func FromBools(bits []bool) (*Angle, error) {
	if len(bits) < 1 || len(bits) > 64 {
		return nil, fmt.Errorf("unsupported angle width %d", len(bits))
	}

	var k uint
	for _, bit := range bits {
		k <<= 1
		if bit {
			k++
		}
	}

	return FromK(uint(len(bits)), k), nil
}

// Bools returns the bits of a, most significant bit first.
func (a *Angle) Bools() []bool {
	bits := make([]bool, a.Bits)
	for i := range bits {
		bits[len(bits)-1-i] = a.K>>i&1 != 0
	}

	return bits
}
