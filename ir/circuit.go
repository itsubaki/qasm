// Package ir defines a circuit intermediate representation shared by compilers,
// optimizers, executors, and renderers. It has no dependency on the OpenQASM parser
// or a simulator. Structured operations preserve expressions and control flow;
// resolved operations can be produced by a later optimization or lowering.
package ir

import (
	"fmt"
	"math"
)

var (
	_ Op = (*Gate)(nil)
	_ Op = (*Measurement)(nil)
	_ Op = (*Reset)(nil)
	_ Op = (*Barrier)(nil)
	_ Op = (*Nop)(nil)
)

// Qubit is a position in Circuit.Qubits.
type Qubit int

// Clbit is a position in Circuit.Clbits.
type Clbit int

// Wire holds optional source metadata. Its position identifies the wire;
// labels do not need to be unique, for example when source scopes reuse a name.
type Wire struct {
	Name  string
	Index *int
}

func (w Wire) Label() string {
	if w.Index != nil {
		return fmt.Sprintf("%s[%d]", w.Name, *w.Index)
	}

	return w.Name
}

// Circuit contains structured or resolved operations. Structured declarations
// introduce named registers; Qubits and Clbits describe resolved wires after
// allocation and broadcasting have been lowered. The zero value is empty.
type Circuit struct {
	Version string
	Qubits  []Wire
	Clbits  []Wire
	Ops     []Op
}

// QubitIDs reports resolved wire IDs. Structured operations retain symbolic
// operands in their expressions and return nil until they are lowered.
type Op interface {
	QubitIDs() []Qubit
}

type ModifierKind string

const (
	Ctrl    ModifierKind = "ctrl"
	NegCtrl ModifierKind = "negctrl"
	Inv     ModifierKind = "inv"
	Pow     ModifierKind = "pow"
)

// Modifier preserves source order: the first modifier is the outermost one.
// Count is positive for Ctrl/NegCtrl and zero otherwise. Power is finite for
// Pow, including zero, and zero otherwise. Implicit control counts are resolved
// to one by the compiler.
type Modifier struct {
	Kind  ModifierKind
	Count int
	Power float64
}

// Gate represents a primitive or a resolved composite gate. A nil Body denotes
// a primitive whose name and parameter signature are interpreted by the backend.
// A non-nil Body contains gates and barriers with resolved parameters; an empty
// Body is the identity. Body operands are local indices into the call's targets,
// so the same body can be reused at different call sites.
//
// Controls consume leading Qubits in modifier order. All modifiers apply to the
// whole gate, including its global phase, and retain their order in Modifiers.
// A zero-target primitive can represent a global phase.
type Gate struct {
	Name      string
	Params    []float64
	Qubits    []Qubit
	Modifiers []Modifier
	Body      []Op
}

type Control struct {
	Qubit    Qubit
	Negative bool
}

func (g *Gate) QubitIDs() []Qubit {
	return g.Qubits
}

// Controls resolves control modifiers to operands without changing Modifiers.
func (g *Gate) Controls() ([]Control, error) {
	if g == nil {
		return nil, fmt.Errorf("nil gate")
	}

	var controls []Control
	for _, mod := range g.Modifiers {
		switch mod.Kind {
		case Ctrl, NegCtrl:
			if mod.Count < 1 || mod.Count > len(g.Qubits)-len(controls) {
				return nil, fmt.Errorf("invalid %s count %d", mod.Kind, mod.Count)
			}

			if mod.Power != 0 {
				return nil, fmt.Errorf("%s modifier has a power", mod.Kind)
			}

			for range mod.Count {
				controls = append(controls, Control{
					Qubit:    g.Qubits[len(controls)],
					Negative: mod.Kind == NegCtrl,
				})
			}
		case Inv:
			if mod.Count != 0 || mod.Power != 0 {
				return nil, fmt.Errorf("inv modifier has a count or power")
			}
		case Pow:
			if mod.Count != 0 || math.IsNaN(mod.Power) || math.IsInf(mod.Power, 0) {
				return nil, fmt.Errorf("invalid pow modifier")
			}
		default:
			return nil, fmt.Errorf("unknown modifier %q", mod.Kind)
		}
	}

	return controls, nil
}

// Targets returns the operands remaining after the controls. Like QubitIDs,
// it returns a view of the gate's operands.
func (g *Gate) Targets() ([]Qubit, error) {
	controls, err := g.Controls()
	if err != nil {
		return nil, err
	}

	return g.Qubits[len(controls):], nil
}

type Measurement struct {
	Qubits []Qubit
	// Clbits may be empty to discard the result. Otherwise each qubit is
	// measured into the classical wire at the same position.
	Clbits []Clbit
}

func (m *Measurement) QubitIDs() []Qubit {
	return m.Qubits
}

type Reset struct {
	Qubits  []Qubit
	Operand Expr
}

func (r *Reset) QubitIDs() []Qubit {
	return r.Qubits
}

// Barrier with no Qubits applies to all quantum wires in the enclosing circuit
// or composite gate body.
type Barrier struct {
	Qubits   []Qubit
	Operands []Expr
}

func (b *Barrier) QubitIDs() []Qubit {
	return b.Qubits
}

// Nop marks operands as used without changing their quantum state. Empty
// operands mean no operation; repeated operands are allowed.
type Nop struct {
	Qubits   []Qubit
	Operands []Expr
}

func (n *Nop) QubitIDs() []Qubit {
	return n.Qubits
}

// Expr represents a literal or an expression evaluated by an optimizer or
// executor. Identifiers are resolved in their enclosing lexical scope.
type Expr interface {
	expression()
}

type Literal struct {
	Value any
	// Kind distinguishes bitstring, duration, and imaginary literals. Numeric
	// and boolean literals use their Go value type and leave Kind empty.
	Kind string
}

func (*Literal) expression() {}

type Identifier struct {
	Name string
}

func (*Identifier) expression() {}

type HardwareQubit struct {
	Index int64
}

func (*HardwareQubit) expression() {}

type UnaryExpr struct {
	Operator string
	Value    Expr
}

func (*UnaryExpr) expression() {}

type BinaryExpr struct {
	Operator string
	Left     Expr
	Right    Expr
}

func (*BinaryExpr) expression() {}

type IndexExpr struct {
	Value   Expr
	Indices []Expr
}

func (*IndexExpr) expression() {}

type RangeExpr struct {
	Start Expr
	Step  Expr
	Stop  Expr
}

func (*RangeExpr) expression() {}

type ArrayExpr struct {
	Values []Expr
}

func (*ArrayExpr) expression() {}

type SetExpr struct {
	Values []Expr
}

func (*SetExpr) expression() {}

type ConcatExpr struct {
	Values []Expr
}

func (*ConcatExpr) expression() {}

type CallExpr struct {
	Name string
	Args []Expr
}

func (*CallExpr) expression() {}

type CastExpr struct {
	Type  Type
	Value Expr
}

func (*CastExpr) expression() {}

// MeasureExpr preserves the quantum operand and the point at which measurement
// takes place. It can occur in a declaration, assignment, return, or expression.
type MeasureExpr struct {
	Operand Expr
}

func (*MeasureExpr) expression() {}

// Type describes a source type before sizes and array dimensions are evaluated.
// Size is nil for scalars without a designator. Element is used by array/complex
// types; Rank represents #dim in an array reference type.
type Type struct {
	Kind       string
	Size       Expr
	Element    *Type
	Dimensions []Expr
	Rank       Expr
	ReadOnly   bool
}

type Declaration struct {
	Name     string
	Type     Type
	Value    Expr
	Constant bool
	Input    bool
	Output   bool
}

func (*Declaration) QubitIDs() []Qubit {
	return nil
}

type Alias struct {
	Name  string
	Value Expr
}

func (*Alias) QubitIDs() []Qubit {
	return nil
}

// GateModifier retains its source order and unevaluated argument. Inv has no
// argument; an omitted ctrl/negctrl count is represented by the literal one.
type GateModifier struct {
	Kind     ModifierKind
	Argument Expr
}

// GateCall is a call before expressions, operand indices, and broadcasting are
// resolved. Gate is the resolved form and can be produced by a later lowering.
type GateCall struct {
	Name      string
	Params    []Expr
	Operands  []Expr
	Modifiers []GateModifier
	Duration  Expr
}

func (*GateCall) QubitIDs() []Qubit {
	return nil
}

type GateDefinition struct {
	Name   string
	Params []string
	Qubits []string
	Body   []Op
}

func (*GateDefinition) QubitIDs() []Qubit {
	return nil
}

type Parameter struct {
	Name string
	Type Type
}

type FunctionDefinition struct {
	Name       string
	Params     []Parameter
	ReturnType *Type
	Body       []Op
}

func (*FunctionDefinition) QubitIDs() []Qubit {
	return nil
}

type Assignment struct {
	Target   Expr
	Operator string
	Value    Expr
}

func (*Assignment) QubitIDs() []Qubit {
	return nil
}

type ExpressionStatement struct {
	Expression Expr
}

func (*ExpressionStatement) QubitIDs() []Qubit {
	return nil
}

type Block struct {
	Body []Op
}

func (*Block) QubitIDs() []Qubit {
	return nil
}

type If struct {
	Condition Expr
	Then      []Op
	Else      []Op
}

func (*If) QubitIDs() []Qubit {
	return nil
}

type While struct {
	Condition Expr
	Body      []Op
}

func (*While) QubitIDs() []Qubit {
	return nil
}

type For struct {
	Variable string
	Type     Type
	Iterable Expr
	Body     []Op
}

func (*For) QubitIDs() []Qubit {
	return nil
}

type SwitchCase struct {
	Values  []Expr
	Default bool
	Body    []Op
}

type Switch struct {
	Value Expr
	Cases []SwitchCase
}

func (*Switch) QubitIDs() []Qubit {
	return nil
}

type Return struct {
	Value Expr
}

func (*Return) QubitIDs() []Qubit {
	return nil
}

type Break struct{}

func (*Break) QubitIDs() []Qubit {
	return nil
}

type Continue struct{}

func (*Continue) QubitIDs() []Qubit {
	return nil
}

type End struct{}

func (*End) QubitIDs() []Qubit {
	return nil
}

// PrimitiveArity reports the parameter and target counts of a resolved
// primitive gate. Controls added by modifiers are excluded.
func PrimitiveArity(name string) (params, targets int, ok bool) {
	switch name {
	case "gphase":
		return 1, 0, true
	case "U":
		return 3, 1, true
	case "x", "y", "z", "h", "s", "sdg", "t", "tdg", "sx", "id", "i":
		return 0, 1, true
	case "p", "phase", "rx", "ry", "rz", "u1":
		return 1, 1, true
	case "u2":
		return 2, 1, true
	case "u3":
		return 3, 1, true
	case "cx", "CX", "cy", "cz", "ch", "swap":
		return 0, 2, true
	case "cp", "cphase", "crx", "cry", "crz":
		return 1, 2, true
	case "cu":
		return 4, 2, true
	case "ccx", "cswap":
		return 0, 3, true
	}
	return 0, 0, false
}
