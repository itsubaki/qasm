// Package executor interprets circuit IR without depending on an OpenQASM parser.
package executor

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/itsubaki/q"
	"github.com/itsubaki/q/math/vector"
	"github.com/itsubaki/qasm/internal/constant"
	"github.com/itsubaki/qasm/internal/semantic"
	"github.com/itsubaki/qasm/ir"
)

var (
	ErrTooManyQubits = errors.New("too many qubits")
	ErrStepLimit     = errors.New("execution step limit exceeded")
)

var (
	errEnd      = errors.New("end")
	errBreak    = errors.New("break")
	errContinue = errors.New("continue")
)

type returned struct {
	value any
}

func (*returned) Error() string {
	return "return"
}

// Result contains the final simulator state and snapshots of global bindings.
// Registers are represented as slices, including scalar registers of length one.
// HardwareQubits maps physical labels to their simulator slots. Resolved wire
// labels are grouped in wire order, since IR labels need not be unique.
type Result struct {
	Q              *q.Q
	Qubits         map[string][]q.Qubit
	Clbits         map[string][]bool
	Variables      map[string]any
	HardwareQubits map[int64]q.Qubit
	// QubitOrder lists global quantum declarations in allocation order, excluding aliases.
	// Resolved wire names are listed once, in order of first appearance.
	QubitOrder []string
	// QubitArrays lists global quantum array names, including aliases.
	QubitArrays []string
	// Names lists global symbols, including definitions and built-in constants.
	Names []string
}

type state struct {
	result                   *Result
	clbits                   []*bool
	resolvedClbits           map[string][]*bool
	inputs                   map[string]any
	maxQubits                int
	maxFractionalPowerQubits int
	maxSteps                 uint64
	steps                    uint64
	rand                     func() float64
}

type executor struct {
	sizes          semantic.Sizes
	gateTargets    []q.Qubit
	returnType     ir.Type
	state          *state
	env            *scope
	collect        *[]*unitary
	inGateFunction bool
	calls          int
}

func (e *executor) clone() *executor {
	return newCloner().executor(e)
}

// Execute evaluates a structured or resolved circuit on a fresh state-vector
// simulator without modifying circuit. Each call starts with zeroed registers.
// Complex values, timing types, and explicit gate durations are unsupported.
// Fractional powers use principal eigenphases and default to at most 10 local
// qubits, configurable with WithMaxFractionalPowerQubits;
// inverse and integer powers execute the original instructions directly.
func Execute(circuit *ir.Circuit, options ...Option) (*Result, error) {
	if err := ir.Validate(circuit); err != nil {
		return nil, err
	}

	e := newExecutor(options...)
	if err := e.resolvedWires(circuit); err != nil {
		return nil, err
	}

	if err := e.execute(circuit.Ops); err != nil && !errors.Is(err, errEnd) {
		return nil, err
	}

	return e.result(e.state.result), nil
}

func newExecutor(options ...Option) *executor {
	result := &Result{
		Q:              q.New(),
		Qubits:         make(map[string][]q.Qubit),
		Clbits:         make(map[string][]bool),
		Variables:      make(map[string]any),
		HardwareQubits: make(map[int64]q.Qubit),
	}

	result.Q.Qubit().Set(vector.New(1))
	e := &executor{
		env: newScope(nil),
		state: &state{
			result:                   result,
			resolvedClbits:           make(map[string][]*bool),
			maxFractionalPowerQubits: 10,
		},
	}

	for _, option := range options {
		option(e)
	}

	if e.state.rand != nil {
		result.Q.SetRand(e.state.rand)
	}

	for name, value := range constant.Numbers() {
		e.env.symbols[name] = &binding{
			value:       value,
			constant:    true,
			compileTime: true,
		}
	}

	return e
}

func (e *executor) result(result *Result) *Result {
	result.Names = slices.Sorted(maps.Keys(e.env.symbols))
	result.QubitArrays = nil

	for name, cells := range e.state.resolvedClbits {
		result.Clbits[name] = (register{
			clbits: cells,
		}).bits()
	}

	for _, name := range result.Names {
		sym := e.env.symbols[name]
		switch value := sym.value.(type) {
		case register:
			if value.qubits != nil {
				result.Qubits[name] = slices.Clone(value.qubits)
				if value.array {
					result.QubitArrays = append(result.QubitArrays, name)
				}
			} else {
				result.Clbits[name] = value.bits()
			}
		case *definition:
		default:
			if sym.typ.Kind != "" {
				result.Variables[name] = snapshot(value)
			}
		}
	}

	return result
}

func (e *executor) enclosed() *executor {
	child := *e
	child.env = newScope(e.env)
	return &child
}

func (e *executor) tick() error {
	if e.state.maxSteps > 0 && e.state.steps >= e.state.maxSteps {
		return ErrStepLimit
	}

	e.state.steps++
	return nil
}

func (e *executor) allocate(size int) ([]q.Qubit, error) {
	if e.collect != nil {
		return nil, fmt.Errorf("cannot allocate qubits in a gate")
	}

	qsim := e.state.result.Q
	if size < 0 || size > math.MaxInt-qsim.NumQubits() {
		return nil, fmt.Errorf("invalid qubit allocation %d", size)
	}

	need := qsim.NumQubits() + size
	if e.state.maxQubits > 0 && need > e.state.maxQubits {
		return nil, fmt.Errorf("need=%d, max=%d: %w", need, e.state.maxQubits, ErrTooManyQubits)
	}

	if need >= 63 {
		return nil, fmt.Errorf("qubit allocation exceeds simulator indexing capacity")
	}

	if size == 0 {
		return []q.Qubit{}, nil
	}

	phase := complex(1, 0)
	if qsim.NumQubits() == 0 {
		phase = qsim.Amplitude()[0]
	}

	qubits := qsim.Zeros(size)
	if phase != 1 {
		for i := range qsim.Amplitude() {
			qsim.Amplitude()[i] *= phase
		}
	}

	return qubits, nil
}

func (e *executor) resolvedWires(circuit *ir.Circuit) error {
	qubits, err := e.allocate(len(circuit.Qubits))
	if err != nil {
		return err
	}

	for i, wire := range circuit.Qubits {
		if _, ok := e.state.result.Qubits[wire.Name]; !ok {
			e.state.result.QubitOrder = append(e.state.result.QubitOrder, wire.Name)
		}

		e.state.result.Qubits[wire.Name] = append(e.state.result.Qubits[wire.Name], qubits[i])
	}

	for _, wire := range circuit.Clbits {
		cell := new(bool)
		e.state.clbits = append(e.state.clbits, cell)
		e.state.resolvedClbits[wire.Name] = append(e.state.resolvedClbits[wire.Name], cell)
	}

	return nil
}

func (e *executor) execute(ops []ir.Op) error {
	if err := semantic.Check(staticScope{e}, ops); err != nil {
		return err
	}

	return e.run(ops)
}
