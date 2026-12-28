package svg_test

import (
	"encoding/xml"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/svg"
)

func ExampleSVG() {
	circuit, err := compiler.Compile(`include "stdgates.inc"; qubit q; h q;`)
	if err != nil {
		panic(err)
	}

	diagram, err := svg.SVG(circuit, svg.DefaultConfig)
	if err != nil {
		panic(err)
	}

	fmt.Printf("%s ... %s", diagram[:4], diagram[len(diagram)-6:])

	// Output:
	// <svg ... </svg>
}

func TestSVG_measurementAssignment(t *testing.T) {
	cases := []struct {
		name string
		text string
		want int
	}{
		{
			name: "scalarAssignment",
			text: `qubit q; bit c; c = measure q;`,
			want: 1,
		},
		{
			name: "scalarDeclaration",
			text: `qubit q; bit c = measure q;`,
			want: 1,
		},
		{
			name: "registerAssignment",
			text: `qubit[2] q; bit[2] c; c = measure q;`,
			want: 2,
		},
		{
			name: "registerDeclaration",
			text: `qubit[2] q; bit[2] c = measure q;`,
			want: 2,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		diagram, err := svg.SVG(circuit, svg.DefaultConfig)
		if err != nil {
			t.Errorf("%s: %s: unexpected error: %v", c.name, c.text, err)
			continue
		}

		if got := strings.Count(diagram, "<polygon"); got != c.want {
			t.Errorf("%s: %s: measurement arrows=%d, want=%d", c.name, c.text, got, c.want)
		}
	}
}

func TestSVG_layoutError(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "index out of range",
			text: `qubit[2] q; U(0,0,0) q[2];`,
			want: "register index 2 out of range",
		},
		{
			name: "duplicate operand",
			text: `qubit q; ctrl @ U(0,0,0) q, q;`,
			want: "duplicate qubit",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		diagram, err := svg.SVG(circuit, svg.DefaultConfig)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got=%v, want containing %q", c.name, err, c.want)
		}

		if diagram != "" {
			t.Errorf("%s: returned partial SVG: %q", c.name, diagram)
		}
	}
}

func TestSVG_controlledGates(t *testing.T) {
	type want struct {
		Controls []int
		Label    string
		Targets  int
	}
	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "firstWireControls",
			text: `cx q[0], q[1];`,
			want: want{
				Controls: []int{0},
				Label:    "X",
				Targets:  1,
			},
		},
		{
			name: "secondWireControls",
			text: `cx q[1], q[0];`,
			want: want{
				Controls: []int{1},
				Label:    "X",
				Targets:  1,
			},
		},
		{
			name: "uppercaseAlias",
			text: `CX q[1], q[0];`,
			want: want{
				Controls: []int{1},
				Label:    "X",
				Targets:  1,
			},
		},
		{
			name: "cy",
			text: `cy q[2], q[1];`,
			want: want{
				Controls: []int{2},
				Label:    "Y",
				Targets:  1,
			},
		},
		{
			name: "cz",
			text: `cz q[2], q[1];`,
			want: want{
				Controls: []int{2},
				Label:    "Z",
				Targets:  1,
			},
		},
		{
			name: "ch",
			text: `ch q[2], q[1];`,
			want: want{
				Controls: []int{2},
				Label:    "H",
				Targets:  1,
			},
		},
		{
			name: "cp",
			text: `cp(pi) q[2], q[1];`,
			want: want{
				Controls: []int{2},
				Label:    "P(pi)",
				Targets:  1,
			},
		},
		{
			name: "crx",
			text: `crx(pi) q[2], q[1];`,
			want: want{
				Controls: []int{2},
				Label:    "RX(pi)",
				Targets:  1,
			},
		},
		{
			name: "cry",
			text: `cry(pi) q[2], q[1];`,
			want: want{
				Controls: []int{2},
				Label:    "RY(pi)",
				Targets:  1,
			},
		},
		{
			name: "crz",
			text: `crz(pi) q[2], q[1];`,
			want: want{
				Controls: []int{2},
				Label:    "RZ(pi)",
				Targets:  1,
			},
		},
		{
			name: "cphase",
			text: `cphase(pi) q[2], q[1];`,
			want: want{
				Controls: []int{2},
				Label:    "PHASE(pi)",
				Targets:  1,
			},
		},
		{
			name: "cu",
			text: `cu(pi,0,0,pi) q[2], q[1];`,
			want: want{
				Controls: []int{2},
				Label:    "CU(pi,0,0,pi)",
				Targets:  1,
			},
		},
		{
			name: "ccx",
			text: `ccx q[2], q[0], q[1];`,
			want: want{
				Controls: []int{2, 0},
				Label:    "X",
				Targets:  1,
			},
		},
		{
			name: "cswap",
			text: `cswap q[2], q[0], q[1];`,
			want: want{
				Controls: []int{2},
				Label:    "SWAP",
				Targets:  2,
			},
		},
		{
			name: "outerControl",
			text: `ctrl @ crx(pi) q[1],q[2],q[0];`,
			want: want{
				Controls: []int{1, 2},
				Label:    "RX(pi)",
				Targets:  1,
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`include "stdgates.inc"; qubit[3] q; ` + c.text)
		if err != nil {
			t.Errorf("%s: Compile(%q): %v", c.name, c.text, err)
			continue
		}

		config := svg.DefaultConfig
		diagram, err := svg.SVG(circuit, config)
		if err != nil {
			t.Errorf("%s: SVG(%q): %v", c.name, c.text, err)
			continue
		}

		var root struct {
			Circles []struct {
				Y int `xml:"cy,attr"`
			} `xml:"circle"`
		}
		if err := xml.Unmarshal([]byte(diagram), &root); err != nil {
			t.Errorf("%s: invalid SVG XML: %v", c.name, err)
			continue
		}

		var got []int
		for _, circle := range root.Circles {
			got = append(got, (circle.Y-config.WireStartY)/config.WireGap)
		}
		if !slices.Equal(got, c.want.Controls) {
			t.Errorf("%s: SVG(%q) control wires = %v, want %v", c.name, c.text, got, c.want.Controls)
		}

		if got := strings.Count(diagram, ">"+c.want.Label+"</text>"); got != c.want.Targets {
			t.Errorf("%s: SVG(%q) %s targets = %d, want %d", c.name, c.text, c.want.Label, got, c.want.Targets)
		}
	}
}

func TestSVG_subroutineArguments(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []int
	}{
		{
			name: "forward",
			text: "f(q[0],q[1]);",
			want: nil,
		},
		{
			name: "forwardNonAdjacent",
			text: "f(q[0],q[2]);",
			want: nil,
		},
		{
			name: "reverse",
			text: "f(q[1],q[0]);",
			want: []int{1, 0},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`def f(qubit a, qubit b) { U(pi,0,pi) a; } qubit[3] q; ` + c.text)
		if err != nil {
			t.Errorf("%s: Compile(%q): %v", c.name, c.text, err)
			continue
		}
		config := svg.DefaultConfig
		diagram, err := svg.SVG(circuit, config)
		if err != nil {
			t.Errorf("%s: SVG(%q): %v", c.name, c.text, err)
			continue
		}

		var root struct {
			Labels []struct {
				Class string `xml:"class,attr"`
				Y     int    `xml:"y,attr"`
				Text  string `xml:",chardata"`
			} `xml:"text"`
		}
		if err := xml.Unmarshal([]byte(diagram), &root); err != nil {
			t.Errorf("%s: invalid SVG XML: %v", c.name, err)
			continue
		}

		got := make(map[string]int)
		for _, label := range root.Labels {
			if label.Class == "argument-label" {
				got[label.Text] = label.Y
			}
		}
		if len(got) != len(c.want) {
			t.Errorf("%s: SVG(%q) argument labels = %d, want %d", c.name, c.text, len(got), len(c.want))
		}

		for position, wire := range c.want {
			want := config.WireStartY + wire*config.WireGap
			if y := got[fmt.Sprint(position)]; y != want {
				t.Errorf("%s: SVG(%q) argument %d y = %d, want %d", c.name, c.text, position, y, want)
			}
		}
	}
}

func TestSVG_negativeControl(t *testing.T) {
	cases := []struct {
		name  string
		theme svg.Theme
	}{
		{
			name:  "paper",
			theme: svg.Paper,
		},
		{
			name:  "cyber",
			theme: svg.Cyber,
		},
	}

	for _, c := range cases {
		config := svg.DefaultConfig
		config.Theme = c.theme

		circuit, err := compiler.Compile(`include "stdgates.inc"; qubit[3] q; ctrl @ negctrl @ x q[0], q[1], q[2];`)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		diagram, err := svg.SVG(circuit, config)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		var root struct {
			Circles []struct {
				Y      int    `xml:"cy,attr"`
				Fill   string `xml:"fill,attr"`
				Stroke string `xml:"stroke,attr"`
			} `xml:"circle"`
		}

		if err := xml.Unmarshal([]byte(diagram), &root); err != nil {
			t.Errorf("%s: invalid SVG XML: %v", c.name, err)
			continue
		}

		if len(root.Circles) != 2 {
			t.Errorf("%s: control circles=%d, want=2", c.name, len(root.Circles))
			continue
		}

		if got := root.Circles[0]; got.Y != config.WireStartY || got.Fill != c.theme.GateStroke {
			t.Errorf("%s: incorrect positive control: %+v", c.name, got)
		}

		if got := root.Circles[1]; got.Y != config.WireStartY+config.WireGap || got.Fill != c.theme.Background || got.Stroke != c.theme.GateStroke {
			t.Errorf("%s: incorrect negative control: %+v", c.name, got)
		}
	}
}

func TestSVG_fixtures(t *testing.T) {
	cases := []struct {
		name string
		file string
	}{
		{
			name: "barrier",
			file: "../testdata/svg/barrier.qasm",
		},
		{
			name: "bell",
			file: "../testdata/svg/bell.qasm",
		},
		{
			name: "broadcast",
			file: "../testdata/svg/broadcast.qasm",
		},
		{
			name: "ghz",
			file: "../testdata/svg/ghz.qasm",
		},
		{
			name: "gphase",
			file: "../testdata/svg/gphase.qasm",
		},
		{
			name: "grover",
			file: "../testdata/svg/grover.qasm",
		},
		{
			name: "inv_qft",
			file: "../testdata/svg/inv_qft.qasm",
		},
		{
			name: "measurement",
			file: "../testdata/svg/measurement.qasm",
		},
		{
			name: "negctrl",
			file: "../testdata/svg/negctrl.qasm",
		},
		{
			name: "quantum_teleportation",
			file: "../testdata/svg/quantum_teleportation.qasm",
		},
		{
			name: "shor15",
			file: "../testdata/svg/shor15.qasm",
		},
	}

	for _, c := range cases {
		text, err := os.ReadFile(c.file)
		if err != nil {
			t.Errorf("%s: %s: read file: %v", c.name, c.file, err)
			continue
		}

		circuit, err := compiler.Compile(string(text))
		if err != nil {
			t.Errorf("%s: %s: compile: %v", c.name, c.file, err)
			continue
		}

		diagram, err := svg.SVG(circuit, svg.DefaultConfig)
		if err != nil {
			t.Errorf("%s: %s: render SVG: %v", c.name, c.file, err)
			continue
		}

		var root struct {
			XMLName xml.Name
		}

		if err := xml.Unmarshal([]byte(diagram), &root); err != nil {
			t.Errorf("%s: %s: invalid SVG XML: %v", c.name, c.file, err)
			continue
		}

		if root.XMLName.Local != "svg" {
			t.Errorf("%s: %s: root=%v, want=svg", c.name, c.file, root.XMLName)
		}
	}
}

func TestSVG_measurementCoordinates(t *testing.T) {
	// The classical wire follows both qubits, including the one declared after measurement.
	const text = `bit c; qubit q; measure q -> c; qubit r;`
	const want = "126,154 122,148 130,148"

	circuit, err := compiler.Compile(text)
	if err != nil {
		t.Fatalf("Compile(%q): %v", text, err)
	}

	diagram, err := svg.SVG(circuit, svg.DefaultConfig)
	if err != nil {
		t.Fatalf("SVG(%q): %v", text, err)
	}

	var root struct {
		Arrows []struct {
			Points string `xml:"points,attr"`
		} `xml:"polygon"`
	}
	if err := xml.Unmarshal([]byte(diagram), &root); err != nil {
		t.Fatalf("invalid SVG XML: %v", err)
	}

	if len(root.Arrows) != 1 || root.Arrows[0].Points != want {
		t.Errorf("SVG(%q) arrows = %v, want points %q", text, root.Arrows, want)
	}
}

func TestSVG_elements(t *testing.T) {
	type want struct {
		Contains []string
		Excludes string
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "phaseCall",
			text: `def flip(qubit a) -> float { U(pi,0,pi) a; return 0; } qubit q; gphase(flip(q));`,
			want: want{
				Contains: []string{">FLIP</text>"},
			},
		},
		{
			name: "negativePowerBase",
			text: `gphase((-2)**2);`,
			want: want{
				Contains: []string{"gphase((-2)**2)"},
			},
		},
		{
			name: "floatDivision",
			text: `gphase(1.0/2.0);`,
			want: want{
				Contains: []string{"gphase(1.0/2.0)"},
			},
		},
		{
			name: "integerDivision",
			text: `gphase(1/2);`,
			want: want{
				Contains: []string{"gphase(1/2)"},
			},
		},
		{
			name: "floatGateArgument",
			text: `qubit q; U(1.0/2.0,0,0) q;`,
			want: want{
				Contains: []string{">U(1.0/2.0,0,0)</text>"},
			},
		},
		{
			name: "matchingWidths",
			text: `bit[4] b; uint[4] n = uint[4]((~b << 1) ^ "0110"); qubit q; U(0,0,0) q;`,
			want: want{
				Contains: []string{">U(0,0,0)</text>"},
			},
		},
		{
			name: "customCX",
			text: `gate cx a, b { U(pi,0,pi) b; } qubit[2] q; cx q[0], q[1];`,
			want: want{
				Contains: []string{">CX</text>"},
				Excludes: "<circle",
			},
		},
		{
			name: "parameterSizedRegister",
			text: `def f(int n, qubit[n] a) { nop a; } qubit[2] q; f(2, q);`,
			want: want{
				Contains: []string{">F</text>"},
			},
		},
		{
			name: "shadowedRegisterWidth",
			text: `const int n = 2; def f(qubit[n] a) { nop a; } qubit[2] q; { int n = 1; f(q); }`,
			want: want{
				Contains: []string{">F</text>"},
			},
		},
		{
			name: "shortCircuitSkipsCall",
			text: `def flip(qubit a) -> bool { U(pi,0,pi) a; return true; } qubit q; bool b = false && flip(q);`,
			want: want{
				Excludes: ">FLIP</text>",
			},
		},
		{
			name: "initializerCall",
			text: `def flip(qubit a) -> int { U(pi,0,pi) a; return 1; } qubit q; int n = 2 + flip(q); bit b = measure q;`,
			want: want{
				Contains: []string{
					`>FLIP</text>`,
					`<polygon`,
				},
			},
		},
		{
			name: "bitInitializerCall",
			text: `def readout(qubit a) -> bit { return measure a; } qubit q; bit b = readout(q);`,
			want: want{
				Contains: []string{
					`>READOUT</text>`,
				},
			},
		},
		{
			name: "rotationAngles",
			text: `include "stdgates.inc"; qubit q; rx(0) q; rx(pi) q;`,
			want: want{
				Contains: []string{
					`>RX(0)</text>`,
					`>RX(pi)</text>`,
				},
			},
		},
		{
			name: "quotedPhase",
			text: `gphase(angle[4]("1000"));`,
			want: want{
				Contains: []string{
					`gphase(angle[4](&#34;1000&#34;))`,
				},
			},
		},
		{
			name: "unaryPhase",
			text: `gphase(pi + +pi);`,
			want: want{
				Contains: []string{
					`gphase(pi+(+pi))`,
				},
			},
		},
		{
			name: "slicePhase",
			text: `gphase(int("101"[0:1]));`,
			want: want{
				Contains: []string{
					`gphase(int(&#34;101&#34;[0:1]))`,
				},
			},
		},
		{
			name: "setPhase",
			text: `gphase(int("101"[{0,2}]));`,
			want: want{
				Contains: []string{
					`gphase(int(&#34;101&#34;[{0,2}]))`,
				},
			},
		},
		{
			name: "reversePhase",
			text: `gphase(int("101"[:-1:0]));`,
			want: want{
				Contains: []string{
					`gphase(int(&#34;101&#34;[:-1:0]))`,
				},
			},
		},
		{
			name: "hardwareModifiers",
			text: `inv @ pow(0.5) @ U(pi, 0, pi) $2; barrier;`,
			want: want{
				Contains: []string{
					">$2</text>",
					">inv @ pow(0.5) @ U(pi,0,pi)</text>",
					`stroke-dasharray="4 2"`,
				},
			},
		},
		{
			name: "globalPhase",
			text: `gphase(pi/2);`,
			want: want{
				Contains: []string{"Global phase: gphase(pi/2)"},
			},
		},
		{
			name: "phaseExpression",
			text: `include "stdgates.inc"; gphase(1 & 3); qubit q; h q;`,
			want: want{
				Contains: []string{"Global phase: gphase(1&amp;3)"},
			},
		},
		{
			name: "controlledPhase",
			text: `qubit q; ctrl @ gphase(pi/2) q;`,
			want: want{
				Contains: []string{">P(pi/2)</text>"},
			},
		},
		{
			name: "phaseWithGates",
			text: `include "stdgates.inc"; qubit[2] q; gphase(pi/4); h q[0]; ctrl(2) @ gphase(pi/2) q[0], q[1]; measure q;`,
			want: want{
				Contains: []string{"Global phase: gphase(pi/4)"},
			},
		},
		{
			name: "subroutineAndReset",
			text: `
				def oracle(float theta, qubit[2] q) { U(theta, 0, 0) q[0]; }
				qubit[2] q; reset q; oracle(pi, q);
			`,
			want: want{
				Contains: []string{">ORACLE</text>"},
				Excludes: "|0⟩",
			},
		},
		{
			name: "bell measurement",
			text: `OPENQASM 3.0; include "stdgates.inc"; qubit[2] q; h q[0]; ctrl @ x q[0], q[1]; measure q;`,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		diagram, err := svg.SVG(circuit, svg.DefaultConfig)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		if !strings.HasPrefix(diagram, "<svg") || !strings.HasSuffix(diagram, "</svg>") {
			t.Errorf("%s: expected an SVG document, got %q", c.name, diagram)
		}

		if c.want.Excludes != "" && strings.Contains(diagram, c.want.Excludes) {
			t.Errorf("%s: unexpected %q", c.name, c.want.Excludes)
		}

		for _, expected := range c.want.Contains {
			if !strings.Contains(diagram, expected) {
				t.Errorf("%s: missing %q", c.name, expected)
			}
		}
	}
}
