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
	k := math.Ldexp(Mod2Pi(radian)/(2*math.Pi), int(bits))
	rounded := math.Round(k)
	if rounded == math.Ldexp(1, int(bits)) {
		rounded = 0
	}

	return encoded(bits, uint(rounded))
}

func encoded(bits, kr uint) *Angle {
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
	mask := (uint(1) << v.Bits) - 1
	return encoded(v.Bits, -v.K&mask)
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
