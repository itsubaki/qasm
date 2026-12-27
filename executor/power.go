package executor

import (
	"fmt"
	"math"
	"math/cmplx"

	"github.com/itsubaki/q/math/eigen"
	"github.com/itsubaki/q/math/matrix"
)

// Pow uses the principal eigenphases in (-pi, pi]. The Hermitian
// real and imaginary parts commute. Diagonalizing both resolves equal cosine
// eigenvalues, including conjugate pairs and the completely degenerate X gate.
func Pow(u *matrix.Matrix, exponent float64) (*matrix.Matrix, error) {
	if !u.IsUnitary(1e-8) {
		return nil, fmt.Errorf("gate is not unitary")
	}

	dagger := u.Dagger()
	h := u.Add(dagger).Mul(0.5)
	s := u.Sub(dagger).Mul(-0.5i)
	v, d, err := eigen.Jacobi(h, 100, 1e-12)
	if err != nil {
		return nil, err
	}

	rotated := matrix.MatMul(v.Dagger(), s, v)
	used := make([]bool, u.Rows)
	basis := v.Clone()
	for i := range u.Rows {
		if used[i] {
			continue
		}

		var group []int
		for j := i; j < u.Rows; j++ {
			if math.Abs(real(d.At(i, i)-d.At(j, j))) < 1e-10 {
				group = append(group, j)
				used[j] = true
			}
		}

		if len(group) < 2 {
			continue
		}

		block := matrix.Zero(len(group), len(group))
		for row, a := range group {
			for col, b := range group {
				block.Set(row, col, rotated.At(a, b))
			}
		}

		w, _, err := eigen.Jacobi(block, 100, 1e-12)
		if err != nil {
			return nil, err
		}

		for row := range u.Rows {
			for col, target := range group {
				var value complex128
				for k, source := range group {
					value += v.At(row, source) * w.At(k, col)
				}

				basis.Set(row, target, value)
			}
		}
	}

	diagonal := matrix.MatMul(basis.Dagger(), u, basis)
	if !diagonal.IsDiagonal(1e-8) {
		return nil, fmt.Errorf("unitary eigendecomposition did not converge")
	}

	powered := matrix.Zero(u.Rows, u.Rows)
	for i := range u.Rows {
		value := diagonal.At(i, i)
		phase := cmplx.Phase(value)
		// Odd multiples of pi can land a few ulps above -pi after
		// exponentiation and phase recovery. Keep this bound at float precision.
		ulp := math.Nextafter(math.Pi, math.Inf(1)) - math.Pi
		if phase <= -math.Pi+4*ulp {
			phase = math.Pi
		}

		powered.Set(i, i, cmplx.Exp(complex(0, phase*exponent)))
	}

	return matrix.MatMul(basis, powered, basis.Dagger()), nil
}
