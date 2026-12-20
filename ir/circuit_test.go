package ir_test

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/ir"
)

func ExampleCircuit() {
	circuit := &ir.Circuit{
		Qubits: []ir.Wire{
			{
				Name: "q0",
			},
			{
				Name: "q1",
			},
		},
		Clbits: []ir.Wire{
			{
				Name: "c",
			},
		},
		Ops: []ir.Op{
			&ir.Gate{
				Name:   "h",
				Qubits: []ir.Qubit{0},
			},
			&ir.Gate{
				Name:   "x",
				Qubits: []ir.Qubit{0, 1},
				Modifiers: []ir.Modifier{
					{
						Kind:  ir.Ctrl,
						Count: 1,
					},
				},
			},
			&ir.Measurement{
				Qubits: []ir.Qubit{1},
				Clbits: []ir.Clbit{0},
			},
		},
	}

	if err := ir.Validate(circuit); err != nil {
		fmt.Println(err)
		return
	}

	for _, op := range circuit.Ops {
		fmt.Printf("%T: %v\n", op, op.QubitIDs())
	}

	// Output:
	// *ir.Gate: [0]
	// *ir.Gate: [0 1]
	// *ir.Measurement: [1]
}

func TestWire_Label(t *testing.T) {
	cases := []struct {
		name string
		wire ir.Wire
		want string
	}{
		{
			name: "scalar",
			wire: ir.Wire{
				Name: "q",
			},
			want: "q",
		},
		{
			name: "indexed",
			wire: ir.Wire{
				Name:  "q",
				Index: new(2),
			},
			want: "q[2]",
		},
	}

	for _, c := range cases {
		if got := c.wire.Label(); got != c.want {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
		}
	}
}

func TestGate_Controls(t *testing.T) {
	type want struct {
		Controls []ir.Control
		Targets  []ir.Qubit
	}

	cases := []struct {
		name string
		mods []ir.Modifier
		want want
	}{
		{
			name: "unmodified",
			want: want{
				Targets: []ir.Qubit{3, 1, 2, 0},
			},
		},
		{
			name: "mixed modifiers",
			mods: []ir.Modifier{
				{
					Kind:  ir.Pow,
					Power: 0.5,
				},
				{
					Kind:  ir.Ctrl,
					Count: 1,
				},
				{
					Kind: ir.Inv,
				},
				{
					Kind:  ir.NegCtrl,
					Count: 2,
				},
				{
					Kind:  ir.Pow,
					Power: -2,
				},
			},
			want: want{
				Controls: []ir.Control{
					{
						Qubit: 3,
					},
					{
						Qubit:    1,
						Negative: true,
					},
					{
						Qubit:    2,
						Negative: true,
					},
				},
				Targets: []ir.Qubit{0},
			},
		},
		{
			name: "zero targets",
			mods: []ir.Modifier{
				{
					Kind:  ir.NegCtrl,
					Count: 4,
				},
			},
			want: want{
				Controls: []ir.Control{
					{
						Qubit:    3,
						Negative: true,
					},
					{
						Qubit:    1,
						Negative: true,
					},
					{
						Qubit:    2,
						Negative: true,
					},
					{
						Qubit:    0,
						Negative: true,
					},
				},
				Targets: []ir.Qubit{},
			},
		},
	}

	for _, c := range cases {
		g := &ir.Gate{
			Name:      "g",
			Qubits:    []ir.Qubit{3, 1, 2, 0},
			Modifiers: slices.Clone(c.mods),
		}

		controls, err := g.Controls()
		if err != nil {
			t.Errorf("%s: g.Controls: %v", c.name, err)
			continue
		}

		if !reflect.DeepEqual(controls, c.want.Controls) {
			t.Errorf("%s: controls=%v, want=%v", c.name, controls, c.want.Controls)
		}

		targets, err := g.Targets()
		if err != nil {
			t.Errorf("%s: g.Targets: %v", c.name, err)
			continue
		}

		if !slices.Equal(targets, c.want.Targets) {
			t.Errorf("%s: targets=%v, want=%v", c.name, targets, c.want.Targets)
		}

		if !slices.Equal(g.Modifiers, c.mods) {
			t.Errorf("%s: changed modifiers: got=%v, want=%v", c.name, g.Modifiers, c.mods)
		}
	}
}

func TestGate_Controls_invalid(t *testing.T) {
	cases := []struct {
		name string
		gate *ir.Gate
		want string
	}{
		{
			name: "nilGate",
			want: "nil gate",
		},
		{
			name: "unknownModifier",
			gate: &ir.Gate{
				Modifiers: []ir.Modifier{
					{
						Kind: "unknown",
					},
				},
			},
			want: `unknown modifier "unknown"`,
		},
		{
			name: "zeroControls",
			gate: &ir.Gate{
				Qubits: []ir.Qubit{0},
				Modifiers: []ir.Modifier{
					{
						Kind: ir.Ctrl,
					},
				},
			},
			want: "invalid ctrl count 0",
		},
		{
			name: "negativeCount",
			gate: &ir.Gate{
				Modifiers: []ir.Modifier{
					{
						Kind:  ir.NegCtrl,
						Count: -1,
					},
				},
			},
			want: "invalid negctrl count -1",
		},
		{
			name: "missingTarget",
			gate: &ir.Gate{
				Qubits: []ir.Qubit{0},
				Modifiers: []ir.Modifier{
					{
						Kind:  ir.Ctrl,
						Count: 2,
					},
				},
			},
			want: "invalid ctrl count 2",
		},
		{
			name: "overlappingControls",
			gate: &ir.Gate{
				Qubits: []ir.Qubit{0},
				Modifiers: []ir.Modifier{
					{
						Kind:  ir.Ctrl,
						Count: 1,
					},
					{
						Kind:  ir.NegCtrl,
						Count: 1,
					},
				},
			},
			want: "invalid negctrl count 1",
		},
		{
			name: "controlWithPower",
			gate: &ir.Gate{
				Qubits: []ir.Qubit{0},
				Modifiers: []ir.Modifier{
					{
						Kind:  ir.Ctrl,
						Count: 1,
						Power: 2,
					},
				},
			},
			want: "ctrl modifier has a power",
		},
		{
			name: "inverseWithCount",
			gate: &ir.Gate{
				Modifiers: []ir.Modifier{
					{
						Kind:  ir.Inv,
						Count: 1,
					},
				},
			},
			want: "inv modifier has a count or power",
		},
		{
			name: "inverseWithPower",
			gate: &ir.Gate{
				Modifiers: []ir.Modifier{
					{
						Kind:  ir.Inv,
						Power: 1,
					},
				},
			},
			want: "inv modifier has a count or power",
		},
		{
			name: "powerWithCount",
			gate: &ir.Gate{
				Modifiers: []ir.Modifier{
					{
						Kind:  ir.Pow,
						Count: 1,
						Power: 0.5,
					},
				},
			},
			want: "invalid pow modifier",
		},
		{
			name: "nanPower",
			gate: &ir.Gate{
				Modifiers: []ir.Modifier{
					{
						Kind:  ir.Pow,
						Power: math.NaN(),
					},
				},
			},
			want: "invalid pow modifier",
		},
		{
			name: "infinitePower",
			gate: &ir.Gate{
				Modifiers: []ir.Modifier{
					{
						Kind:  ir.Pow,
						Power: math.Inf(1),
					},
				},
			},
			want: "invalid pow modifier",
		},
	}

	for _, c := range cases {
		if _, err := c.gate.Controls(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Controls: error=%v, want containing %q", c.name, err, c.want)
		}

		if _, err := c.gate.Targets(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Targets: error=%v, want containing %q", c.name, err, c.want)
		}
	}
}
