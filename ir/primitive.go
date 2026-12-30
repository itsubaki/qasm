package ir

// Signature counts the intrinsic operands of a primitive, before modifiers.
// Controlled gates include their controls in Targets. Base is their target gate.
type Signature struct {
	Parameters int
	Targets    int
	Controls   int
	Base       string
}

// BuiltinGates enumerates the gates available without stdgates.inc.
func BuiltinGates(yield func(string, Signature) bool) {
	for _, name := range []string{"U", "gphase"} {
		sig, _ := Primitive(name)
		if !yield(name, sig) {
			return
		}
	}
}

// Primitive recognizes the case-sensitive names accepted by the simulator.
func Primitive(name string) (Signature, bool) {
	switch name {
	case "gphase":
		return Signature{
			Parameters: 1,
		}, true
	case "U", "u3":
		return Signature{
			Parameters: 3,
			Targets:    1,
		}, true
	case "x", "y", "z", "h", "s", "sdg", "t", "tdg", "sx", "id", "i":
		return Signature{
			Targets: 1,
		}, true
	case "p", "phase", "rx", "ry", "rz", "u1":
		return Signature{
			Parameters: 1,
			Targets:    1,
		}, true
	case "u2":
		return Signature{
			Parameters: 2,
			Targets:    1,
		}, true
	case "swap":
		return Signature{
			Targets: 2,
		}, true
	case "cx", "CX":
		return Signature{
			Targets:  2,
			Controls: 1,
			Base:     "x",
		}, true
	case "cy", "cz", "ch":
		return Signature{
			Targets:  2,
			Controls: 1,
			Base:     name[1:],
		}, true
	case "cp", "cphase", "crx", "cry", "crz":
		return Signature{
			Parameters: 1,
			Targets:    2,
			Controls:   1,
			Base:       name[1:],
		}, true
	case "cu":
		return Signature{
			Parameters: 4,
			Targets:    2,
			Controls:   1,
			Base:       "U",
		}, true
	case "ccx":
		return Signature{
			Targets:  3,
			Controls: 2,
			Base:     "x",
		}, true
	case "cswap":
		return Signature{
			Targets:  3,
			Controls: 1,
			Base:     "swap",
		}, true
	}

	return Signature{}, false
}

// PrimitiveArity reports the parameter and target counts before modifiers.
func PrimitiveArity(name string) (params, targets int, ok bool) {
	sig, ok := Primitive(name)
	return sig.Parameters, sig.Targets, ok
}
