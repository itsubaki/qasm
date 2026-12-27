package executor_test

import (
	"fmt"
	"math"
	"math/cmplx"
	"testing"

	"github.com/itsubaki/q/math/epsilon"
	"github.com/itsubaki/q/math/matrix"
	"github.com/itsubaki/q/quantum/gate"
	"github.com/itsubaki/qasm/executor"
)

func ExamplePow() {
	root, err := executor.Pow(gate.X(), 0.5)
	if err != nil {
		fmt.Println(err)
		return
	}

	squared := root.MatMul(root)
	fmt.Println(squared.Equal(gate.X()))

	// Output:
	// true
}

func TestPow(t *testing.T) {
	cases := []struct {
		name string
		in   *matrix.Matrix
		p    float64
		tol  []float64
		want *matrix.Matrix
	}{
		{
			name: "identityExponent",
			in:   gate.X(),
			p:    1,
			want: gate.X(),
		},
		{
			name: "squaredX",
			in:   gate.X(),
			p:    2,
			want: gate.I(),
		},
		{
			name: "inverseT",
			in:   gate.T(),
			p:    -1,
			want: gate.T().Dagger(),
		},
		{
			name: "zeroExponent",
			in:   gate.X(),
			p:    0,
			want: gate.I(),
		},
		{
			name: "zeroExponentU",
			in:   gate.U(0.7, 0.3, 1.1),
			p:    0,
			want: gate.I(),
		},
		{
			name: "squareRootX",
			// sqrt(X)
			in: gate.X(),
			p:  0.5,
			want: gate.New(
				[]complex128{
					complex(0.5, 0.5),
					complex(0.5, -0.5),
				},
				[]complex128{
					complex(0.5, -0.5),
					complex(0.5, 0.5),
				},
			),
		},
		{
			name: "squareRootBelowPi",
			in:   matrix.Identity(2).Mul(cmplx.Exp(complex(0, math.Pi-5e-13))),
			p:    0.5,
			tol:  []float64{1e-12},
			want: matrix.Identity(2).Mul(1i),
		},
		{
			name: "squareRootAtPi",
			in:   matrix.Identity(2).Mul(cmplx.Exp(complex(0, math.Pi))),
			p:    0.5,
			tol:  []float64{1e-12},
			want: matrix.Identity(2).Mul(1i),
		},
		{
			name: "squareRootAtNegativePi",
			in:   matrix.Identity(2).Mul(cmplx.Exp(complex(0, -math.Pi))),
			p:    0.5,
			tol:  []float64{1e-12},
			want: matrix.Identity(2).Mul(1i),
		},
		{
			name: "squareRootAtNegativeThreePi",
			in:   matrix.Identity(2).Mul(cmplx.Exp(complex(0, -3*math.Pi))),
			p:    0.5,
			tol:  []float64{1e-12},
			want: matrix.Identity(2).Mul(1i),
		},
		{
			name: "squareRootAbovePi",
			in:   matrix.Identity(2).Mul(cmplx.Exp(complex(0, math.Pi+5e-13))),
			p:    0.5,
			tol:  []float64{1e-12},
			want: matrix.Identity(2).Mul(-1i),
		},
		{
			name: "negativeIdentity",
			// -I
			in:   matrix.Identity(2).Mul(complex(-1, 0)),
			p:    2,
			want: matrix.Identity(2),
		},
	}

	for _, c := range cases {
		got, err := executor.Pow(c.in, c.p)
		if err != nil {
			t.Errorf("%s: Pow(%v, %v): %v", c.name, c.in, c.p, err)
			continue
		}

		if !got.Equal(c.want, c.tol...) {
			t.Errorf("%s: Pow(%v, %v) = %v, want %v", c.name, c.in, c.p, got, c.want)
		}
	}
}

func TestPow_compose(t *testing.T) {
	cases := []struct {
		name string
		in   *matrix.Matrix
		a    float64
		b    float64
	}{
		{
			name: "twoHalfX",
			in:   gate.X(),
			a:    0.5,
			b:    0.5,
		},
		{
			name: "fractionalHadamard",
			in:   gate.H(),
			a:    0.3,
			b:    0.7,
		},
		{
			name: "quarterU",
			in:   gate.U(0.7, 0.3, 1.1),
			a:    0.25,
			b:    0.75,
		},
		{
			name: "fractionalU",
			in:   gate.U(1.2, 2.0, 0.5),
			a:    0.6,
			b:    0.2,
		},
		{
			name: "nearIdentity",
			in:   gate.U(1e-10, 0, 0),
			a:    0.5,
			b:    0.5,
		},
		{
			name: "nearPi",
			in:   gate.U(math.Pi-1e-10, 0, 0),
			a:    0.3,
			b:    0.7,
		},
		{
			name: "oppositeU",
			in:   gate.U(0.9, 0.2, 1.3),
			a:    0.5,
			b:    -0.5,
		},
		{
			name: "nearHalfU",
			in:   gate.U(0.8, math.Pi, math.Pi),
			a:    0.49,
			b:    0.51,
		},
		{
			name: "oppositeX",
			in:   gate.X(),
			a:    0.5,
			b:    -0.5,
		},
		{
			name: "oppositeHadamard",
			in:   gate.H(),
			a:    0.5,
			b:    -0.5,
		},
	}

	for _, c := range cases {
		// U^a * U^b = U^(a+b)
		a, err := executor.Pow(c.in, c.a)
		if err != nil {
			t.Errorf("%s: Pow(%v, %v): %v", c.name, c.in, c.a, err)
			continue
		}

		b, err := executor.Pow(c.in, c.b)
		if err != nil {
			t.Errorf("%s: Pow(%v, %v): %v", c.name, c.in, c.b, err)
			continue
		}

		ab, err := executor.Pow(c.in, c.a+c.b)
		if err != nil {
			t.Errorf("%s: Pow(%v, %v): %v", c.name, c.in, c.a+c.b, err)
			continue
		}

		if got := a.MatMul(b); !got.Equal(ab) {
			t.Errorf("%s: Pow(%v, %v) * Pow(%v, %v) = %v, want %v", c.name, c.in, c.a, c.in, c.b, got, ab)
		}
	}
}

func FuzzPow(f *testing.F) {
	cases := []struct {
		p      float64
		theta  float64
		phi    float64
		lambda float64
	}{
		{
			p:      0.5,
			theta:  0.1,
			phi:    0.2,
			lambda: 0.3,
		},
		{
			p:      1.0,
			theta:  0.0,
			phi:    0.0,
			lambda: 0.0,
		},
		{
			p:      0.3,
			theta:  math.Pi,
			phi:    0.0,
			lambda: 0.0,
		},
	}

	for _, c := range cases {
		f.Add(c.p, c.theta, c.phi, c.lambda)
	}

	isInvalid := func(v ...float64) bool {
		for _, f := range v {
			if math.IsNaN(f) || math.IsInf(f, 0) {
				return true
			}
		}

		return false
	}

	f.Fuzz(func(t *testing.T, p, theta, phi, lambda float64) {
		if isInvalid(p, theta, phi, lambda) {
			return
		}

		if epsilon.IsZeroF64(p) {
			return
		}

		p = math.Mod(p, 4)
		theta = math.Mod(theta, math.Pi)
		phi = math.Mod(phi, 2*math.Pi)
		lambda = math.Mod(lambda, 2*math.Pi)
		u := gate.U(theta, phi, lambda)

		up, err := executor.Pow(u, p)
		if err != nil {
			t.Errorf("Pow(%v, %v): %v", u, p, err)
			return
		}

		inverse, err := executor.Pow(u, -p)
		if err != nil {
			t.Errorf("Pow(%v, %v): %v", u, -p, err)
			return
		}

		if !up.MatMul(inverse).Equal(matrix.Identity(2)) {
			t.Errorf("p=%v, theta=%v, phi=%v, lambda=%v", p, theta, phi, lambda)
		}
	})
}
