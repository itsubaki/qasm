package ir_test

import (
	"math"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/ir"
)

func TestValidate(t *testing.T) {
	body := []ir.Op{
		&ir.Gate{Name: "h", Qubits: []ir.Qubit{0}},
		&ir.Barrier{},
		&ir.Gate{Name: "cx", Qubits: []ir.Qubit{0, 1}},
	}

	circuit := &ir.Circuit{
		Qubits: []ir.Wire{{Name: "a"}, {Name: "b"}, {Name: "c"}, {Name: "d"}},
		Clbits: []ir.Wire{{Name: "c0"}, {Name: "c1"}},
		Ops: []ir.Op{
			&ir.Gate{
				Name:      "g",
				Qubits:    []ir.Qubit{3, 0, 2},
				Modifiers: []ir.Modifier{{Kind: ir.Ctrl, Count: 1}},
				Body:      body,
			},
			&ir.Gate{
				Name:   "g",
				Qubits: []ir.Qubit{1, 3},
				Body:   body,
			},
			&ir.Measurement{Qubits: []ir.Qubit{2, 0}, Clbits: []ir.Clbit{1, 0}},
			&ir.Measurement{Qubits: []ir.Qubit{3}},
			&ir.Reset{Qubits: []ir.Qubit{2, 1}},
			&ir.Barrier{Qubits: []ir.Qubit{0, 3}},
			&ir.Barrier{},
			&ir.Gate{
				Name:   "gphase",
				Params: []float64{math.Pi},
			},
			&ir.Gate{
				Name:      "gphase",
				Params:    []float64{math.Pi / 2},
				Qubits:    []ir.Qubit{2, 0},
				Modifiers: []ir.Modifier{{Kind: ir.NegCtrl, Count: 2}},
			},
			&ir.Gate{
				Name:   "identity",
				Qubits: []ir.Qubit{2, 3},
				Body:   []ir.Op{},
			},
		},
	}

	if err := ir.Validate(circuit); err != nil {
		t.Fatal(err)
	}

	if len(body[0].QubitIDs()) != 1 || body[0].QubitIDs()[0] != 0 {
		t.Errorf("changed shared gate body: %v", body[0].QubitIDs())
	}

	if err := ir.Validate(&ir.Circuit{}); err != nil {
		t.Fatal(err)
	}
}

func TestValidate_invalid(t *testing.T) {
	cases := []struct {
		op   ir.Op
		want string
	}{
		{
			want: "unsupported operation <nil>",
		},
		{
			op:   &unknownOp{},
			want: "unsupported operation *ir_test.unknownOp",
		},
		{
			op:   (*ir.Gate)(nil),
			want: "nil gate",
		},
		{
			op:   &ir.Gate{},
			want: "gate has no name",
		},
		{
			op:   &ir.Gate{Name: "g", Qubits: []ir.Qubit{-1}},
			want: "qubit -1 out of range for size 3",
		},
		{
			op:   &ir.Gate{Name: "g", Qubits: []ir.Qubit{3}},
			want: "qubit 3 out of range for size 3",
		},
		{
			op:   &ir.Gate{Name: "g", Qubits: []ir.Qubit{0, 0}},
			want: "duplicate qubit 0",
		},
		{
			op:   &ir.Gate{Name: "g", Params: []float64{math.Inf(-1)}},
			want: `gate "g" parameter must be finite`,
		},
		{
			op:   &ir.Gate{Name: "g", Params: []float64{math.NaN()}},
			want: `gate "g" parameter must be finite`,
		},
		{
			op:   &ir.Gate{Name: "g", Modifiers: []ir.Modifier{{Kind: ir.Ctrl}}},
			want: "invalid ctrl count 0",
		},
		{
			op:   (*ir.Measurement)(nil),
			want: "nil measurement",
		},
		{
			op:   &ir.Measurement{},
			want: "measurement has no qubits",
		},
		{
			op:   &ir.Measurement{Qubits: []ir.Qubit{3}},
			want: "qubit 3 out of range for size 3",
		},
		{
			op:   &ir.Measurement{Qubits: []ir.Qubit{0, 0}},
			want: "duplicate qubit 0",
		},
		{
			op:   &ir.Measurement{Qubits: []ir.Qubit{0, 1}, Clbits: []ir.Clbit{0}},
			want: "measurement size mismatch: qubits=2, clbits=1",
		},
		{
			op:   &ir.Measurement{Qubits: []ir.Qubit{0}, Clbits: []ir.Clbit{-1}},
			want: "clbit -1 out of range for size 2",
		},
		{
			op:   &ir.Measurement{Qubits: []ir.Qubit{0}, Clbits: []ir.Clbit{2}},
			want: "clbit 2 out of range for size 2",
		},
		{
			op:   &ir.Measurement{Qubits: []ir.Qubit{0, 1}, Clbits: []ir.Clbit{0, 0}},
			want: "duplicate clbit 0",
		},
		{
			op:   (*ir.Reset)(nil),
			want: "nil reset",
		},
		{
			op:   &ir.Reset{},
			want: "reset has no qubits",
		},
		{
			op:   &ir.Reset{Qubits: []ir.Qubit{3}},
			want: "qubit 3 out of range for size 3",
		},
		{
			op:   (*ir.Barrier)(nil),
			want: "nil barrier",
		},
		{
			op:   &ir.Barrier{Qubits: []ir.Qubit{2, 2}},
			want: "duplicate qubit 2",
		},
		{
			op: &ir.Gate{
				Name:      "g",
				Qubits:    []ir.Qubit{0, 1},
				Modifiers: []ir.Modifier{{Kind: ir.Ctrl, Count: 1}},
				Body:      []ir.Op{&ir.Gate{Name: "h", Qubits: []ir.Qubit{1}}},
			},
			want: `gate "g" body[0]: qubit 1 out of range for size 1`,
		},
		{
			op: &ir.Gate{
				Name:   "g",
				Qubits: []ir.Qubit{0},
				Body:   []ir.Op{&ir.Barrier{Qubits: []ir.Qubit{1}}},
			},
			want: `gate "g" body[0]: qubit 1 out of range for size 1`,
		},
		{
			op:   &ir.Gate{Name: "g", Body: []ir.Op{&ir.Reset{Qubits: []ir.Qubit{0}}}},
			want: `gate "g" body[0]: non-unitary gate operation *ir.Reset`,
		},
		{
			op:   &ir.Gate{Name: "g", Body: []ir.Op{&ir.Measurement{Qubits: []ir.Qubit{0}}}},
			want: `gate "g" body[0]: non-unitary gate operation *ir.Measurement`,
		},
		{
			op:   &ir.Gate{Name: "g", Body: []ir.Op{nil}},
			want: `gate "g" body[0]: non-unitary gate operation <nil>`,
		},
	}

	for _, c := range cases {
		circuit := &ir.Circuit{
			Qubits: make([]ir.Wire, 3),
			Clbits: make([]ir.Wire, 2),
			Ops:    []ir.Op{&ir.Barrier{}, c.op},
		}

		want := "operation[1]: " + c.want
		if err := ir.Validate(circuit); err == nil || err.Error() != want {
			t.Errorf("got=%v, want=%v", err, want)
		}
	}

	var circuit *ir.Circuit
	if err := ir.Validate(circuit); err == nil || err.Error() != "nil circuit" {
		t.Errorf("got=%v, want=nil circuit", err)
	}
}

func TestValidate_recursive(t *testing.T) {
	g := &ir.Gate{Name: "g", Qubits: []ir.Qubit{0}}
	h := &ir.Gate{Name: "h", Qubits: []ir.Qubit{0}}
	g.Body = []ir.Op{h}
	h.Body = []ir.Op{g}

	circuit := &ir.Circuit{
		Qubits: []ir.Wire{{Name: "q"}},
		Ops:    []ir.Op{g},
	}

	if err := ir.Validate(circuit); err == nil || !strings.Contains(err.Error(), `recursive gate "g"`) {
		t.Errorf("got=%v, want=recursive gate error", err)
	}
}

type unknownOp struct{}

func (*unknownOp) QubitIDs() []ir.Qubit {
	return nil
}
