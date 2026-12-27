package optimizer_test

import (
	"math"
	"testing"

	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/optimizer"
)

func TestRemoveIdentities(t *testing.T) {
	type want struct {
		Ops     int
		Changed bool
	}

	cases := []struct {
		name string
		ops  []ir.Op
		want want
	}{
		{
			name: "removeIdentity",
			ops: []ir.Op{
				&ir.Gate{
					Name:   "id",
					Qubits: []ir.Qubit{0},
				},
			},
			want: want{
				Changed: true,
			},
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
			want: want{
				Ops: 1,
			},
		},
		{
			name: "invalidPrimitiveSignature",
			ops: []ir.Op{
				&ir.Gate{
					Name: "id",
				},
			},
			want: want{
				Ops: 1,
			},
		},
	}

	for _, c := range cases {
		circuit := &ir.Circuit{
			Ops: c.ops,
		}

		changed, err := optimizer.RemoveIdentities(circuit)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if changed != c.want.Changed || len(circuit.Ops) != c.want.Ops {
			t.Errorf("%s: got=%v/%d, want=%v/%d", c.name, changed, len(circuit.Ops), c.want.Changed, c.want.Ops)
		}
	}
}

func TestCancelInverses(t *testing.T) {
	type want struct {
		Ops     int
		Changed bool
	}

	cases := []struct {
		name string
		ops  []ir.Op
		want want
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
			want: want{
				Ops: 2,
			},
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
			want: want{
				Ops: 2,
			},
		},
	}

	for _, c := range cases {
		circuit := &ir.Circuit{
			Ops: c.ops,
		}

		changed, err := optimizer.CancelInverses(circuit)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if changed != c.want.Changed || len(circuit.Ops) != c.want.Ops {
			t.Errorf("%s: got=%v/%d, want=%v/%d", c.name, changed, len(circuit.Ops), c.want.Changed, c.want.Ops)
		}
	}
}

func TestMergeRotations(t *testing.T) {
	type want struct {
		Ops     int
		Changed bool
	}

	cases := []struct {
		name string
		ops  []ir.Op
		want want
	}{
		{
			name: "rounded angle sum",
			ops: []ir.Op{
				&ir.Gate{
					Name:   "ry",
					Params: []float64{math.Pi},
					Qubits: []ir.Qubit{0},
				},
				&ir.Gate{
					Name:   "ry",
					Params: []float64{1e16},
					Qubits: []ir.Qubit{0},
				},
			},
			want: want{
				Ops: 2,
			},
		},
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
			want: want{
				Ops:     1,
				Changed: true,
			},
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
			want: want{
				Ops: 2,
			},
		},
	}

	for _, c := range cases {
		circuit := &ir.Circuit{
			Ops: c.ops,
		}

		changed, err := optimizer.MergeRotations(circuit)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if changed != c.want.Changed || len(circuit.Ops) != c.want.Ops {
			t.Errorf("%s: got=%v/%d, want=%v/%d", c.name, changed, len(circuit.Ops), c.want.Changed, c.want.Ops)
		}
	}
}
