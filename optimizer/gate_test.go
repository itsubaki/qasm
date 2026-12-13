package optimizer_test

import (
	"math"
	"testing"

	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/optimizer"
)

func TestRemoveIdentities(t *testing.T) {
	cases := []struct {
		name    string
		ops     []ir.Op
		want    int
		changed bool
	}{
		{
			name: "removeIdentity",
			ops: []ir.Op{
				&ir.Gate{
					Name:   "id",
					Qubits: []ir.Qubit{0},
				},
			},
			changed: true,
		},
		{
			name: "unknownIdentity",
			ops: []ir.Op{
				&ir.Gate{
					Name:   "custom",
					Qubits: []ir.Qubit{0},
					Modifiers: []ir.Modifier{
						{
							Kind:  ir.Pow,
							Power: 0,
						},
					},
				},
			},
			want: 1,
		},
	}

	for _, c := range cases {
		circuit := &ir.Circuit{
			Ops: c.ops,
		}

		changed, err := optimizer.RemoveIdentities(circuit)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		if changed != c.changed || len(circuit.Ops) != c.want {
			t.Errorf("%s: got=%v/%d, want=%v/%d", c.name, changed, len(circuit.Ops), c.changed, c.want)
		}
	}
}

func TestRemoveIdentities_invalidSignature(t *testing.T) {
	cases := []struct {
		name    string
		ops     []ir.Op
		want    int
		changed bool
	}{
		{
			name: "invalidPrimitiveSignature",
			ops: []ir.Op{
				&ir.Gate{
					Name: "id",
				},
			},
			want: 1,
		},
	}

	for _, c := range cases {
		circuit := &ir.Circuit{
			Ops: c.ops,
		}

		changed, err := optimizer.RemoveIdentities(circuit)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		if changed != c.changed || len(circuit.Ops) != c.want {
			t.Errorf("%s: got=%v/%d, want=%v/%d", c.name, changed, len(circuit.Ops), c.changed, c.want)
		}
	}
}

func TestCancelInverses(t *testing.T) {
	cases := []struct {
		name    string
		ops     []ir.Op
		want    int
		changed bool
	}{
		{
			name: "differentWires",
			ops: []ir.Op{
				&ir.Gate{
					Name:   "x",
					Qubits: []ir.Qubit{0},
				},
				&ir.Gate{
					Name:   "x",
					Qubits: []ir.Qubit{1},
				},
			},
			want: 2,
		},
		{
			name: "customGateCall",
			ops: []ir.Op{
				&ir.GateCall{
					Name: "x",
				},
				&ir.GateCall{
					Name: "x",
				},
			},
			want: 2,
		},
	}

	for _, c := range cases {
		circuit := &ir.Circuit{
			Ops: c.ops,
		}

		changed, err := optimizer.CancelInverses(circuit)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		if changed != c.changed || len(circuit.Ops) != c.want {
			t.Errorf("%s: got=%v/%d, want=%v/%d", c.name, changed, len(circuit.Ops), c.changed, c.want)
		}
	}
}

func TestMergeRotations(t *testing.T) {
	cases := []struct {
		name    string
		ops     []ir.Op
		want    int
		changed bool
	}{
		{
			name: "mergeRotations",
			ops: []ir.Op{
				&ir.Gate{
					Name:   "ry",
					Params: []float64{0.25},
					Qubits: []ir.Qubit{0},
				},
				&ir.Gate{
					Name:   "ry",
					Params: []float64{0.5},
					Qubits: []ir.Qubit{0},
				},
			},
			want:    1,
			changed: true,
		},
		{
			name: "overflow",
			ops: []ir.Op{
				&ir.Gate{
					Name:   "ry",
					Params: []float64{math.MaxFloat64},
					Qubits: []ir.Qubit{0},
				},
				&ir.Gate{
					Name:   "ry",
					Params: []float64{math.MaxFloat64},
					Qubits: []ir.Qubit{0},
				},
			},
			want: 2,
		},
	}

	for _, c := range cases {
		circuit := &ir.Circuit{
			Ops: c.ops,
		}

		changed, err := optimizer.MergeRotations(circuit)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		if changed != c.changed || len(circuit.Ops) != c.want {
			t.Errorf("%s: got=%v/%d, want=%v/%d", c.name, changed, len(circuit.Ops), c.changed, c.want)
		}
	}
}
