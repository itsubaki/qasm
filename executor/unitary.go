package executor

import (
	"fmt"
	"math"
	"math/cmplx"
	"slices"

	"github.com/itsubaki/q"
	"github.com/itsubaki/q/math/matrix"
	"github.com/itsubaki/q/quantum/gate"
	"github.com/itsubaki/qasm/ir"
)

// A unitary is a matrix leaf or a sequence. Controls apply to the whole node,
// including zero-target phases; repetition never expands a gate's body.
type unitary struct {
	matrix   *matrix.Matrix
	targets  []q.Qubit
	controls []ir.Control
	body     []*unitary
	repeat   uint64
}

func (u *unitary) inverse() *unitary {
	out := *u
	if u.matrix != nil {
		out.matrix = u.matrix.Dagger()
		return &out
	}

	out.body = make([]*unitary, len(u.body))
	for i, child := range u.body {
		out.body[len(u.body)-1-i] = child.inverse()
	}

	return &out
}

func (u *unitary) qubits() []q.Qubit {
	out := slices.Clone(u.targets)
	for _, control := range u.controls {
		out = append(out, q.Qubit(control.Qubit))
	}

	for _, child := range u.body {
		out = append(out, child.qubits()...)
	}

	slices.Sort(out)
	return slices.Compact(out)
}

func (u *unitary) apply(qsim *q.Q, inherited []ir.Control, tick func() error) error {
	controls := append(slices.Clone(inherited), u.controls...)
	for range u.repeat {
		if err := tick(); err != nil {
			return err
		}

		if u.matrix == nil {
			for _, child := range u.body {
				if err := child.apply(qsim, controls, tick); err != nil {
					return err
				}
			}

			continue
		}

		ids := make([]q.Qubit, len(controls))
		for i, control := range controls {
			ids[i] = q.Qubit(control.Qubit)
			if control.Negative {
				qsim.X(ids[i])
			}
		}

		qsim.MC(u.matrix, ids, u.targets)
		for i, control := range controls {
			if control.Negative {
				qsim.X(ids[i])
			}
		}
	}

	return nil
}

func (u *unitary) remap(indices map[q.Qubit]q.Qubit) *unitary {
	out := *u
	out.targets = make([]q.Qubit, len(u.targets))
	for i, target := range u.targets {
		out.targets[i] = indices[target]
	}

	out.controls = slices.Clone(u.controls)
	for i, control := range u.controls {
		out.controls[i].Qubit = ir.Qubit(indices[q.Qubit(control.Qubit)])
	}

	out.body = make([]*unitary, len(u.body))
	for i, child := range u.body {
		out.body[i] = child.remap(indices)
	}

	return &out
}

// Canonicalize odd multiples before exponentiation loses the original
// angle at the branch cut. Leave nearby phases and large arguments alone.
func canonicalPhase(x float64) float64 {
	n := math.Round(x / math.Pi)
	// At large magnitudes even unrelated arguments can round to n*pi.
	// Only snap an exact product whose phase is already close to the cut.
	if math.Abs(n) < 1<<52 && int64(n)%2 != 0 && x == n*math.Pi && math.Abs(math.Sin(x)) < 1e-12 {
		return math.Pi
	}

	return x
}

func primitive(name string, params []float64, targets []q.Qubit) (*unitary, error) {
	var m *matrix.Matrix
	var numParams, numTargets int
	switch name {
	case "gphase":
		numParams = 1
	case "U":
		numParams, numTargets = 3, 1
	case "x", "y", "z", "h", "s", "sdg", "t", "tdg", "sx", "id", "i":
		numTargets = 1
	case "p", "phase", "rx", "ry", "rz", "u1":
		numParams, numTargets = 1, 1
	case "u2":
		numParams, numTargets = 2, 1
	case "u3":
		numParams, numTargets = 3, 1
	case "cx", "CX", "cy", "cz", "ch", "swap":
		numTargets = 2
	case "cp", "cphase", "crx", "cry", "crz":
		numParams, numTargets = 1, 2
	case "cu":
		numParams, numTargets = 4, 2
	case "ccx", "cswap":
		numTargets = 3
	default:
		return nil, fmt.Errorf("unknown primitive gate %q", name)
	}

	if len(params) != numParams || len(targets) != numTargets {
		return nil, fmt.Errorf("%s: got %d parameters and %d qubits, want %d and %d", name, len(params), len(targets), numParams, numTargets)
	}

	for _, param := range params {
		if math.IsNaN(param) || math.IsInf(param, 0) {
			return nil, fmt.Errorf("%s: non-finite parameter", name)
		}
	}

	if name == "swap" {
		m = gate.Swap(2, 0, 1)
	} else if name == "cu" {
		u, err := primitive("U", params[:3], targets[1:])
		if err != nil {
			return nil, err
		}

		u.matrix = u.matrix.Mul(cmplx.Exp(complex(0, params[3]-params[0]/2)))
		u.controls = []ir.Control{
			{
				Qubit: ir.Qubit(targets[0]),
			},
		}

		return u, nil
	} else if numTargets > 1 {
		base, count := name[1:], 1
		if name == "CX" {
			base = "x"
		}

		if name == "cphase" {
			base = "phase"
		}

		if name == "ccx" {
			base, count = "x", 2
		}

		u, err := primitive(base, params, targets[count:])
		if err != nil {
			return nil, err
		}

		for _, control := range targets[:count] {
			u.controls = append(u.controls, ir.Control{
				Qubit: ir.Qubit(control),
			})
		}

		return u, nil
	} else {
		switch name {
		case "U":
			m = gate.U(params[0], canonicalPhase(params[1]), canonicalPhase(params[2])).Mul(cmplx.Exp(complex(0, params[0]/2)))
		case "gphase":
			m = matrix.New([]complex128{cmplx.Exp(complex(0, canonicalPhase(params[0])))})
		case "x":
			m = gate.X()
		case "y":
			m = gate.Y()
		case "z":
			m = gate.Z()
		case "h":
			m = gate.H()
		case "s", "sdg":
			m = gate.S()
			if name == "sdg" {
				m = m.Dagger()
			}
		case "t", "tdg":
			m = gate.T()
			if name == "tdg" {
				m = m.Dagger()
			}
		case "sx":
			m = matrix.New([]complex128{(1 + 1i) / 2, (1 - 1i) / 2}, []complex128{(1 - 1i) / 2, (1 + 1i) / 2})
		case "id", "i":
			m = matrix.Identity(2)
		case "p", "phase", "u1":
			m = gate.U(0, 0, canonicalPhase(params[0]))
		case "rx":
			m = gate.RX(params[0])
		case "ry":
			m = gate.RY(params[0])
		case "rz":
			m = gate.RZ(params[0])
		case "u2":
			m = gate.U(math.Pi/2, params[0], params[1]).Mul(cmplx.Exp(complex(0, -(params[0]+params[1])/2)))
		case "u3":
			m = gate.U(params[0], params[1], params[2]).Mul(cmplx.Exp(complex(0, -(params[1]+params[2])/2)))
		}
	}

	return &unitary{
		matrix:  m,
		targets: targets,
		repeat:  1,
	}, nil
}
