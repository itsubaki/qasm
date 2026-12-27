package angle

import (
	"cmp"
	"fmt"
	"math"
)

type Angle struct {
	Bits      uint
	BitString string
	K         uint
}

func New(bits uint, radian float64) *Angle {
	// Quantize the magnitude before negating so adding a full turn
	// cannot erase small negative angles.
	k := math.Ldexp(Mod2Pi(math.Abs(radian))/(2*math.Pi), int(bits))
	rounded := math.RoundToEven(k)
	if rounded == math.Ldexp(1, int(bits)) {
		rounded = 0
	}

	n := uint(rounded)
	if radian < 0 {
		n = -n
	}

	return FromBits(bits, n)
}

// FromBits interprets the low bits of kr as a binary fraction of one turn.
func FromBits(bits, kr uint) *Angle {
	kr &= (uint(1) << bits) - 1
	return &Angle{
		Bits:      bits,
		BitString: fmt.Sprintf("%0*b", bits, kr),
		K:         kr,
	}
}

// Compare orders angles by their exact fractions of a turn.
func (v *Angle) Compare(w *Angle) int {
	bits := max(v.Bits, w.Bits)
	return cmp.Compare(v.K<<(bits-v.Bits), w.K<<(bits-w.Bits))
}

// Neg returns the additive inverse modulo one turn at the same precision.
func (v *Angle) Neg() *Angle {
	return FromBits(v.Bits, -v.K)
}

// Add returns the sum modulo one turn at the wider precision.
func (v *Angle) Add(w *Angle) *Angle {
	bits := max(v.Bits, w.Bits)
	return FromBits(bits, v.K<<(bits-v.Bits)+w.K<<(bits-w.Bits))
}

// Sub returns the difference modulo one turn at the wider precision.
func (v *Angle) Sub(w *Angle) *Angle {
	bits := max(v.Bits, w.Bits)
	return FromBits(bits, v.K<<(bits-v.Bits)-w.K<<(bits-w.Bits))
}

// Resize converts the encoded fraction of a turn without passing through
// float64. Narrowing rounds to the nearest value, breaking ties to even.
func (v *Angle) Resize(bits uint) *Angle {
	if bits == v.Bits {
		return v
	}

	if bits > v.Bits {
		return FromBits(bits, v.K<<(bits-v.Bits))
	}

	shift := v.Bits - bits
	k := v.K >> shift
	rest := v.K - (k << shift)
	half := uint(1) << (shift - 1)
	if rest > half || rest == half && k&1 != 0 {
		k++
	}

	return FromBits(bits, k)
}

// Mul scales the angle modulo one turn at its original precision.
func (v *Angle) Mul(n uint) *Angle {
	return FromBits(v.Bits, v.K*n)
}

// Div divides the encoded angle, discarding any remainder.
func (v *Angle) Div(n uint) (*Angle, error) {
	if n == 0 {
		return nil, fmt.Errorf("division by zero")
	}

	return FromBits(v.Bits, v.K/n), nil
}

func (v *Angle) Radian() float64 {
	return 2 * math.Pi * math.Ldexp(float64(v.K), -int(v.Bits))
}

func (v *Angle) String() string {
	return fmt.Sprintf("%v(%d,%s)", v.Radian(), v.K, v.BitString)
}

func Mod2Pi(radian float64) float64 {
	mod := math.Mod(radian, 2*math.Pi)
	if mod < 0 {
		mod += 2 * math.Pi
	}

	return mod
}
