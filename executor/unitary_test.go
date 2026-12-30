package executor_test

import (
	"fmt"
	"math"
	"math/cmplx"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
)

func TestExecute_openQASM3(t *testing.T) {
	// OpenQASM U includes the global phase exp(iθ/2). Adding 2π to
	// any parameter leaves the full matrix unchanged.
	// https://openqasm.com/versions/3.0/language/gates.html#built-in-single-qubit-gate-u
	cases := []struct {
		name   string
		theta  float64
		phi    float64
		lambda float64
		want   [2][2]complex128
	}{
		{
			name:   "identity",
			theta:  0,
			phi:    0,
			lambda: 0,
			want: [2][2]complex128{
				{1, 0},
				{0, 1},
			},
		},
		{
			name:   "X",
			theta:  math.Pi,
			phi:    0,
			lambda: math.Pi,
			want: [2][2]complex128{
				{0, 1i},
				{1i, 0},
			},
		},
		{
			name:   "H",
			theta:  math.Pi / 2,
			phi:    0,
			lambda: math.Pi,
			want: [2][2]complex128{
				{0.5 + 0.5i, 0.5 + 0.5i},
				{0.5 + 0.5i, -0.5 - 0.5i},
			},
		},
		{
			name:   "fullTurn",
			theta:  2 * math.Pi,
			phi:    0,
			lambda: 0,
			want: [2][2]complex128{
				{1, 0},
				{0, 1},
			},
		},
		{
			name:   "general",
			theta:  0.7,
			phi:    0.3,
			lambda: 1.1,
			want: [2][2]complex128{
				{cmplx.Rect(math.Cos(0.35), 0.35), -cmplx.Rect(math.Sin(0.35), 1.45)},
				{cmplx.Rect(math.Sin(0.35), 0.65), cmplx.Rect(math.Cos(0.35), 1.75)},
			},
		},
		{
			name:   "thetaPlusTurn",
			theta:  0.7 + 2*math.Pi,
			phi:    0.3,
			lambda: 1.1,
			want: [2][2]complex128{
				{cmplx.Rect(math.Cos(0.35), 0.35), -cmplx.Rect(math.Sin(0.35), 1.45)},
				{cmplx.Rect(math.Sin(0.35), 0.65), cmplx.Rect(math.Cos(0.35), 1.75)},
			},
		},
		{
			name:   "phiPlusTurn",
			theta:  0.7,
			phi:    0.3 + 2*math.Pi,
			lambda: 1.1,
			want: [2][2]complex128{
				{cmplx.Rect(math.Cos(0.35), 0.35), -cmplx.Rect(math.Sin(0.35), 1.45)},
				{cmplx.Rect(math.Sin(0.35), 0.65), cmplx.Rect(math.Cos(0.35), 1.75)},
			},
		},
		{
			name:   "lambdaPlusTurn",
			theta:  0.7,
			phi:    0.3,
			lambda: 1.1 + 2*math.Pi,
			want: [2][2]complex128{
				{cmplx.Rect(math.Cos(0.35), 0.35), -cmplx.Rect(math.Sin(0.35), 1.45)},
				{cmplx.Rect(math.Sin(0.35), 0.65), cmplx.Rect(math.Cos(0.35), 1.75)},
			},
		},
	}

	for _, c := range cases {
		for col := range 2 {
			var prepare string
			if col == 1 {
				prepare = "U(pi,0,pi) q; gphase(-pi/2);"
			}

			source := fmt.Sprintf("qubit q; %s U(%.17g, %.17g, %.17g) q;", prepare, c.theta, c.phi, c.lambda)
			circuit, err := compiler.Compile(source)
			if err != nil {
				t.Errorf("%s: compile: %v", c.name, err)
				continue
			}

			result, err := executor.Execute(circuit)
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
				continue
			}

			amplitudes := result.Q.Amplitude()
			if len(amplitudes) != len(c.want) {
				t.Errorf("%s: column %d has %d amplitudes, want %d", c.name, col, len(amplitudes), len(c.want))
				continue
			}

			for row, got := range amplitudes {
				if cmplx.Abs(got-c.want[row][col]) > 1e-12 {
					t.Errorf("%s: U[%d,%d]=%v, want %v", c.name, row, col, got, c.want[row][col])
				}
			}
		}
	}
}

func TestExecute_gates(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []complex128
	}{
		{
			name: "Bell",
			text: `qubit[2] q; h q[0]; cx q[0], q[1];`,
			want: []complex128{
				complex(1/math.Sqrt2, 0),
				0,
				0,
				complex(1/math.Sqrt2, 0),
			},
		},
		{
			name: "cu with zero gamma cancels controlled U",
			text: `
				qubit[2] q;
				h q[0];
				cu(pi,0,0,0) q[0],q[1];
				inv @ ctrl @ U(pi,0,0) q[0],q[1];
				h q[0];
			`,
			want: []complex128{1, 0, 0, 0},
		},
		{
			name: "pure function in gate parameter",
			text: `
				def twice(float a) -> float { return 2*a; }
				gate g(a) b { rx(twice(a)) b; }
				qubit q;
				g(pi/2) q;
			`,
			want: []complex128{0, -1i},
		},
		{
			name: "composite inverse",
			text: `gate g(a) q { h q; p(a) q; } qubit q; g(pi/3) q; inv @ g(pi/3) q;`,
			want: []complex128{
				1,
				0,
			},
		},
		{
			name: "composite repetition",
			text: `gate g q { x q; z q; } qubit q; pow(2) @ g q;`,
			want: []complex128{
				-1,
				0,
			},
		},
		{
			name: "fractional composite power",
			text: `gate g q { h q; z q; h q; } qubit q; pow(0.5) @ g q;`,
			want: []complex128{
				(1 + 1i) / 2,
				(1 - 1i) / 2,
			},
		},
		{
			name: "controlled composite phase",
			text: `gate g q { gphase(pi); x q; } qubit[2] q;
				x q[0]; ctrl @ g q[0], q[1];`,
			want: []complex128{
				0,
				0,
				0,
				-1,
			},
		},
		{
			name: "power of controlled gate",
			text: `qubit[2] q; x q[0]; pow(0.5) @ ctrl @ x q[0], q[1];`,
			want: []complex128{
				0,
				0,
				(1 + 1i) / 2,
				(1 - 1i) / 2,
			},
		},
		{
			name: "controlled powered gate",
			text: `qubit[2] q; x q[0]; ctrl @ pow(0.5) @ x q[0], q[1];`,
			want: []complex128{
				0,
				0,
				(1 + 1i) / 2,
				(1 - 1i) / 2,
			},
		},
		{
			name: "power of negative controlled gate",
			text: `qubit[2] q; pow(0.5) @ negctrl @ x q[0], q[1];`,
			want: []complex128{
				(1 + 1i) / 2,
				(1 - 1i) / 2,
				0,
				0,
			},
		},
		{
			name: "controlled negative powered gate",
			text: `qubit[2] q; negctrl @ pow(0.5) @ x q[0], q[1];`,
			want: []complex128{
				(1 + 1i) / 2,
				(1 - 1i) / 2,
				0,
				0,
			},
		},
		{
			name: "mixed controls and global phase",
			text: `qubit[3] q; h q; ctrl @ negctrl @ gphase(pi) q[0], q[2];`,
			want: []complex128{
				complex(1/math.Sqrt(8), 0),
				complex(1/math.Sqrt(8), 0),
				complex(1/math.Sqrt(8), 0),
				complex(1/math.Sqrt(8), 0),
				complex(-1/math.Sqrt(8), 0),
				complex(1/math.Sqrt(8), 0),
				complex(-1/math.Sqrt(8), 0),
				complex(1/math.Sqrt(8), 0),
			},
		},
		{
			name: "fractional swap",
			text: `qubit[2] q; x q[1]; pow(0.5) @ swap q[0], q[1];`,
			want: []complex128{
				0,
				(1 + 1i) / 2,
				(1 - 1i) / 2,
				0,
			},
		},
		{
			name: "controlled fractional swap with nonadjacent targets",
			text: `qubit[3] q; h q[1]; x q[2];
				ctrl @ pow(0.5) @ swap q[1],q[2],q[0];`,
			want: []complex128{
				1: complex(1/math.Sqrt2, 0),
				3: complex(1, 1) / complex(2*math.Sqrt2, 0),
				6: complex(1, -1) / complex(2*math.Sqrt2, 0),
				7: 0,
			},
		},
		{
			name: "negative controlled fractional swap with nonadjacent targets",
			text: `qubit[3] q; h q[1]; x q[2];
				negctrl @ pow(0.5) @ swap q[1],q[2],q[0];`,
			want: []complex128{
				1: complex(1, 1) / complex(2*math.Sqrt2, 0),
				3: complex(1/math.Sqrt2, 0),
				4: complex(1, -1) / complex(2*math.Sqrt2, 0),
				7: 0,
			},
		},
		{
			name: "modifier order",
			text: `qubit q; x q; inv @ pow(0.5) @ z q;`,
			want: []complex128{
				0,
				-1i,
			},
		},
		{
			name: "power after inverse",
			text: `qubit q; x q; pow(0.5) @ inv @ z q;`,
			want: []complex128{
				0,
				1i,
			},
		},
		{
			name: "fractional composite phase",
			text: `gate g q { gphase(pi/2); x q; } qubit q; pow(0.5) @ g q;`,
			want: []complex128{
				complex(1/math.Sqrt2, 0),
				complex(0, 1/math.Sqrt2),
			},
		},
		{
			name: "rotated conjugate eigenphases",
			text: `qubit q; pow(0.5) @ rx(pi) q;`,
			want: []complex128{
				complex(1/math.Sqrt2, 0),
				complex(0, -1/math.Sqrt2),
			},
		},
		{
			name: "fractional power conjugate eigenphases",
			text: `qubit q; h q; pow(0.5) @ rz(pi) q;`,
			want: []complex128{
				cmplx.Exp(-1i*math.Pi/4) / math.Sqrt2,
				cmplx.Exp(1i*math.Pi/4) / math.Sqrt2,
			},
		},
		{
			name: "negative and zero powers",
			text: `qubit q; pow(-1) @ s q; pow(0) @ x q;`,
			want: []complex128{
				1,
				0,
			},
		},
		{
			name: "phase before allocation",
			text: `gphase(pi/2); qubit q;`,
			want: []complex128{
				1i,
				0,
			},
		},
		{
			name: "zero qubits phase",
			text: `gphase(pi/2);`,
			want: []complex128{
				1i,
			},
		},
		{
			name: "zero qubits fractional phase",
			text: `pow(0.5) @ gphase(pi/2);`,
			want: []complex128{
				cmplx.Exp(1i * math.Pi / 4),
			},
		},
		{
			name: "global phase on entangled state",
			text: `qubit[2] q; h q[0]; cx q[0],q[1]; gphase(pi/2);`,
			want: []complex128{
				complex(0, 1/math.Sqrt2),
				0,
				0,
				complex(0, 1/math.Sqrt2),
			},
		},
		{
			name: "empty register",
			text: `qubit[0] q; x q; bit[0] m = measure q; reset q;`,
			want: []complex128{
				1,
			},
		},
		{
			name: "controlled identity",
			text: `gate g a, b {} qubit[3] q; x q[0]; ctrl @ g q[0], q[1], q[2];`,
			want: []complex128{
				0,
				0,
				0,
				0,
				1,
				0,
				0,
				0,
			},
		},
		{
			name: "gate loop parameter",
			text: `gate g(n) q { for int i in [1:int(n)] { x q; } }
				qubit q; g(3) q;`,
			want: []complex128{
				0,
				1,
			},
		},
		{
			name: "composite with controls and phase",
			text: `gate g a,b,c {
				h a;
				ctrl @ x a,c;
				negctrl @ x c,b;
				ctrl @ gphase(pi/2) a;
				swap b,c;
			}
			qubit[3] q; g q[0],q[1],q[2];`,
			want: []complex128{
				0,
				complex(1/math.Sqrt2, 0),
				0,
				0,
				0,
				0,
				complex(0, 1/math.Sqrt2),
				0,
			},
		},
		{
			name: "inherited control with nonadjacent targets and controlled swap",
			text: `gate g a,b,c {
				h a;
				ctrl @ x a,c;
				negctrl @ x c,b;
				ctrl @ gphase(pi/2) a;
				swap b,c;
			}
			qubit[4] q; h q[3]; ctrl @ g q[3],q[2],q[0],q[1];`,
			want: []complex128{
				0:  complex(1/math.Sqrt2, 0),
				5:  0.5,
				11: 0.5i,
				15: 0,
			},
		},
		{
			name: "fractional composite matrix with remapped targets",
			text: `gate g a,b {
				h a;
				cx a,b;
				gphase(pi/2);
				swap a,b;
				negctrl @ x a,b;
			}
			qubit[4] q;
			pow(0.5) @ g q[3],q[1];
			pow(0.5) @ g q[3],q[1];`,
			want: []complex128{
				4:  complex(0, 1/math.Sqrt2),
				5:  complex(0, 1/math.Sqrt2),
				15: 0,
			},
		},
		{
			name: "inverse and repeated swap",
			text: `qubit[3] q; x q[2];
			inv @ swap q[2],q[0];
			pow(2) @ swap q[0],q[2];`,
			want: []complex128{
				4: 1,
				7: 0,
			},
		},
		{
			name: "mixed controls with multiple negative controls in superposition",
			text: `qubit[4] q; h q[0]; h q[2]; x q[3];
				ctrl @ negctrl(2) @ y q[3],q[2],q[0],q[1];`,
			want: []complex128{
				3:  0.5,
				5:  0.5i,
				9:  0.5,
				11: 0.5,
				15: 0,
			},
		},
		{
			name: "negative controlled swap preserves control state",
			text: `qubit[3] q; h q[0]; x q[1];
				negctrl @ swap q[0],q[2],q[1];
				p(pi/2) q[0];`,
			want: []complex128{
				1: complex(1/math.Sqrt2, 0),
				6: complex(0, 1/math.Sqrt2),
				7: 0,
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile("include \"stdgates.inc\";\n" + c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit, executor.WithMaxSteps(100000))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := result.Q.Amplitude(); len(got) != len(c.want) {
			t.Errorf("%s: amplitudes length=%d, want=%d", c.name, len(got), len(c.want))
		} else {
			for i, v := range c.want {
				if cmplx.Abs(got[i]-v) > 1e-8 {
					t.Errorf("%s: amplitude[%d]=%v, want=%v", c.name, i, got[i], v)
				}
			}
		}
	}
}

func TestExecute_controlledPhase(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []complex128
	}{
		{
			name: "controlled 2*pi is identity",
			text: `qubit[2] q; h q[0]; ctrl @ U(2*pi, 0, 0) q[0], q[1]; h q[0];`,
			want: []complex128{
				1,
				0,
				0,
				0,
			},
		},
		{
			name: "negative controlled 2*pi is identity",
			text: `qubit[2] q; h q[0]; negctrl @ U(2*pi, 0, 0) q[0], q[1]; h q[0];`,
			want: []complex128{
				1,
				0,
				0,
				0,
			},
		},
		{
			name: "controlled iX produces a relative phase",
			text: `qubit[2] q; h q[0]; ctrl @ U(pi, 0, pi) q[0], q[1]; cx q[0], q[1]; h q[0];`,
			want: []complex128{
				0.5 + 0.5i,
				0,
				0.5 - 0.5i,
				0,
			},
		},
		{
			name: "gphase applies once with spectators",
			text: `qubit[3] q; gphase(pi/2);`,
			want: []complex128{
				1i,
				0,
				0,
				0,
				0,
				0,
				0,
				0,
			},
		},
		{
			name: "broadcast H includes one correction per call",
			text: `qubit[2] q; qubit spectator; h q;`,
			want: []complex128{
				0.5,
				0,
				0.5,
				0,
				0.5,
				0,
				0.5,
				0,
			},
		},
		{
			name: "broadcast CX preserves phase",
			text: `qubit[2] c; qubit[2] t; x c; cx c, t;`,
			want: []complex128{
				0,
				0,
				0,
				0,
				0,
				0,
				0,
				0,
				0,
				0,
				0,
				0,
				0,
				0,
				0,
				1,
			},
		},
		{
			name: "positive",
			text: `qubit[3] q; h q; ctrl @ gphase(pi/2) q[0];`,
			want: []complex128{
				math.Sqrt2 / 4, math.Sqrt2 / 4, math.Sqrt2 / 4, math.Sqrt2 / 4,
				1i * math.Sqrt2 / 4, 1i * math.Sqrt2 / 4, 1i * math.Sqrt2 / 4, 1i * math.Sqrt2 / 4,
			},
		},
		{
			name: "negative",
			text: `qubit[3] q; h q; negctrl @ gphase(pi/2) q[0];`,
			want: []complex128{
				1i * math.Sqrt2 / 4, 1i * math.Sqrt2 / 4, 1i * math.Sqrt2 / 4, 1i * math.Sqrt2 / 4,
				math.Sqrt2 / 4, math.Sqrt2 / 4, math.Sqrt2 / 4, math.Sqrt2 / 4,
			},
		},
		{
			name: "twoPositive",
			text: `qubit[3] q; h q; ctrl(2) @ gphase(pi/2) q[0], q[1];`,
			want: []complex128{
				math.Sqrt2 / 4, math.Sqrt2 / 4, math.Sqrt2 / 4, math.Sqrt2 / 4,
				math.Sqrt2 / 4, math.Sqrt2 / 4, 1i * math.Sqrt2 / 4, 1i * math.Sqrt2 / 4,
			},
		},
		{
			name: "positiveThenNegative",
			text: `qubit[3] q; h q; ctrl @ negctrl @ gphase(pi/2) q[0], q[1];`,
			want: []complex128{
				math.Sqrt2 / 4, math.Sqrt2 / 4, math.Sqrt2 / 4, math.Sqrt2 / 4,
				1i * math.Sqrt2 / 4, 1i * math.Sqrt2 / 4, math.Sqrt2 / 4, math.Sqrt2 / 4,
			},
		},
		{
			name: "negativeThenPositive",
			text: `qubit[3] q; h q; negctrl @ ctrl @ gphase(pi/2) q[2], q[0];`,
			want: []complex128{
				math.Sqrt2 / 4, math.Sqrt2 / 4, math.Sqrt2 / 4, math.Sqrt2 / 4,
				1i * math.Sqrt2 / 4, math.Sqrt2 / 4, 1i * math.Sqrt2 / 4, math.Sqrt2 / 4,
			},
		},
		{
			name: "twoNegative",
			text: `qubit[3] q; h q; negctrl(2) @ gphase(pi/2) q[2], q[0];`,
			want: []complex128{
				1i * math.Sqrt2 / 4, math.Sqrt2 / 4, 1i * math.Sqrt2 / 4, math.Sqrt2 / 4,
				math.Sqrt2 / 4, math.Sqrt2 / 4, math.Sqrt2 / 4, math.Sqrt2 / 4,
			},
		},
		{
			name: "inverse",
			text: `qubit[3] q; h q; inv @ ctrl @ gphase(-pi/2) q[0];`,
			want: []complex128{
				math.Sqrt2 / 4, math.Sqrt2 / 4, math.Sqrt2 / 4, math.Sqrt2 / 4,
				1i * math.Sqrt2 / 4, 1i * math.Sqrt2 / 4, 1i * math.Sqrt2 / 4, 1i * math.Sqrt2 / 4,
			},
		},
		{
			name: "power",
			text: `qubit[3] q; h q; ctrl @ pow(2) @ gphase(pi/4) q[0];`,
			want: []complex128{
				math.Sqrt2 / 4, math.Sqrt2 / 4, math.Sqrt2 / 4, math.Sqrt2 / 4,
				1i * math.Sqrt2 / 4, 1i * math.Sqrt2 / 4, 1i * math.Sqrt2 / 4, 1i * math.Sqrt2 / 4,
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`include "../testdata/stdgates.qasm";` + c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		got := result.Q.Amplitude()
		if len(got) != len(c.want) {
			t.Errorf("%s: got %d amplitudes, want %d", c.name, len(got), len(c.want))
			continue
		}

		for i := range got {
			if cmplx.Abs(got[i]-c.want[i]) > 1e-12 {
				t.Errorf("%s: amplitude[%d]=%v, want %v", c.name, i, got[i], c.want[i])
			}
		}
	}
}
