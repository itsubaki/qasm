package optimizer

import (
	"math"
	"reflect"
	"slices"

	"github.com/itsubaki/qasm/ir"
)

// Only resolved gates have backend-defined primitive semantics. GateCall names
// may refer to user definitions and are deliberately not matched by name.
func knownGate(gate *ir.Gate) bool {
	if gate.Body != nil {
		for _, op := range gate.Body {
			child, ok := op.(*ir.Gate)
			if !ok || !knownGate(child) {
				return false
			}
		}

		return true
	}

	targets, err := gate.Targets()
	if err != nil {
		return false
	}

	var params, qubits int
	switch gate.Name {
	case "gphase":
		params = 1
	case "U", "u3":
		params, qubits = 3, 1
	case "x", "y", "z", "h", "s", "sdg", "t", "tdg", "sx", "id", "i":
		qubits = 1
	case "rx", "ry", "rz", "p", "phase", "u1":
		params, qubits = 1, 1
	case "u2":
		params, qubits = 2, 1
	case "cx", "CX", "cy", "cz", "ch", "swap":
		qubits = 2
	case "cp", "cphase", "crx", "cry", "crz":
		params, qubits = 1, 2
	case "cu":
		params, qubits = 4, 2
	case "ccx", "cswap":
		qubits = 3
	default:
		return false
	}

	return len(gate.Params) == params && len(targets) == qubits
}

func removeIdentities(circuit *ir.Circuit) (bool, error) {
	r := &rewriter{
		sequence: func(ops []ir.Op) ([]ir.Op, bool) {
			var changed bool
			out := ops[:0]
			for _, op := range ops {
				if gate, ok := op.(*ir.Gate); ok && identity(gate) {
					changed = true
					continue
				}

				out = append(out, op)
			}

			return out, changed
		},
	}

	return r.circuit(circuit)
}

func identity(gate *ir.Gate) bool {
	if !knownGate(gate) {
		return false
	}

	for _, mod := range gate.Modifiers {
		if mod.Kind == ir.Pow && mod.Power == 0 {
			return true
		}
	}

	if gate.Body != nil {
		return len(gate.Body) == 0
	}

	switch gate.Name {
	case "id", "i":
		return true
	case "U", "u3", "rx", "ry", "rz", "p", "phase", "u1", "cp", "cphase", "crx", "cry", "crz", "gphase":
		for _, param := range gate.Params {
			if param != 0 {
				return false
			}
		}

		return true
	default:
		return false
	}
}

func cancelInverses(circuit *ir.Circuit) (bool, error) {
	return rewritePairs(circuit, func(left, right *ir.Gate) (*ir.Gate, bool) {
		if inversePair(left, right) {
			return nil, true
		}

		return nil, false
	})
}

func inversePair(left, right *ir.Gate) bool {
	if !knownGate(left) || !knownGate(right) || !slices.Equal(left.Qubits, right.Qubits) {
		return false
	}

	if sameBase(left, right) {
		if outerInverse(left.Modifiers, right.Modifiers) || outerInverse(right.Modifiers, left.Modifiers) {
			return true
		}
	}

	if left.Body != nil || right.Body != nil || !slices.Equal(left.Modifiers, right.Modifiers) || !linearModifiers(left.Modifiers) {
		return false
	}

	if len(left.Params) != 0 || len(right.Params) != 0 {
		return false
	}

	if left.Name == right.Name {
		switch left.Name {
		case "x", "y", "z", "h", "cx", "CX", "cy", "cz", "ch", "swap", "ccx", "cswap":
			return true
		}
	}

	return left.Name == "s" && right.Name == "sdg" || left.Name == "sdg" && right.Name == "s" ||
		left.Name == "t" && right.Name == "tdg" || left.Name == "tdg" && right.Name == "t"
}

func sameBase(left, right *ir.Gate) bool {
	return left.Name == right.Name && slices.Equal(left.Params, right.Params) && reflect.DeepEqual(left.Body, right.Body)
}

func outerInverse(left, right []ir.Modifier) bool {
	return len(left) > 0 && left[0].Kind == ir.Inv && slices.Equal(left[1:], right)
}

// Inverse and controls preserve angle addition. Spectral powers, especially
// fractional powers, cannot in general be replaced by scaling rotation angles.
func linearModifiers(mods []ir.Modifier) bool {
	for _, mod := range mods {
		if mod.Kind == ir.Pow {
			return false
		}
	}

	return true
}

func mergeRotations(circuit *ir.Circuit) (bool, error) {
	return rewritePairs(circuit, func(left, right *ir.Gate) (*ir.Gate, bool) {
		if left.Body != nil || right.Body != nil || left.Name != right.Name || !knownGate(left) || !knownGate(right) {
			return nil, false
		}

		if !slices.Equal(left.Qubits, right.Qubits) || !slices.Equal(left.Modifiers, right.Modifiers) || !linearModifiers(left.Modifiers) {
			return nil, false
		}

		switch left.Name {
		case "rx", "ry", "rz", "p", "phase", "u1", "cp", "cphase", "crx", "cry", "crz", "gphase":
		default:
			return nil, false
		}

		angle := left.Params[0] + right.Params[0]
		if math.IsNaN(angle) || math.IsInf(angle, 0) {
			return nil, false
		}

		out := *left
		out.Params = []float64{angle}
		return &out, true
	})
}

func rewritePairs(circuit *ir.Circuit, pair func(*ir.Gate, *ir.Gate) (*ir.Gate, bool)) (bool, error) {
	r := &rewriter{
		sequence: func(ops []ir.Op) ([]ir.Op, bool) {
			var changed bool
			out := ops[:0]
			for _, op := range ops {
				if len(out) > 0 {
					left, leftOK := out[len(out)-1].(*ir.Gate)
					right, rightOK := op.(*ir.Gate)
					if leftOK && rightOK {
						if gate, updated := pair(left, right); updated {
							out = out[:len(out)-1]
							if gate != nil {
								out = append(out, gate)
							}
							changed = true
							continue
						}
					}
				}

				out = append(out, op)
			}

			return out, changed
		},
	}

	return r.circuit(circuit)
}
