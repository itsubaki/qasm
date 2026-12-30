package svg_test

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/svg"
)

func ExampleRender() {
	circuit, err := compiler.Compile(`
		include "stdgates.inc";
		def oracle(qubit[3] q) {}
		qubit[3] q; bit c;
		h q[0]; ctrl @ x q[0], q[1];
		barrier q; barrier q[0], q[2];
		oracle(q);
		measure q[0] -> c;
	`)
	if err != nil {
		panic(err)
	}

	layout, err := svg.NewLayout(circuit)
	if err != nil {
		panic(err)
	}

	diagram, err := svg.Render(layout, svg.DefaultConfig)
	if err != nil {
		panic(err)
	}

	fmt.Printf("%s ... %s", diagram[:4], diagram[len(diagram)-6:])

	// Output:
	// <svg ... </svg>
}

func TestRender_parameterLabels(t *testing.T) {
	circuit := &ir.Circuit{
		Qubits: []ir.Wire{
			{Name: "a"},
			{Name: "b"},
		},
		Ops: []ir.Op{
			&ir.Gate{
				Name:   "rx",
				Params: []float64{0.123456789},
				Qubits: []ir.Qubit{0},
			},
			&ir.Gate{
				Name:   "CX",
				Qubits: []ir.Qubit{0, 1},
			},
		},
	}

	layout, err := svg.NewLayout(circuit)
	if err != nil {
		t.Fatalf("NewLayout: %v", err)
	}

	diagram, err := svg.Render(layout, svg.DefaultConfig)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	for _, label := range []string{">RX(0.123456789)</text>", ">X</text>", "<circle"} {
		if !strings.Contains(diagram, label) {
			t.Errorf("Render: missing %q", label)
		}
	}

	var root struct {
		Rects []struct {
			X     int `xml:"x,attr"`
			Width int `xml:"width,attr"`
		} `xml:"rect"`
	}
	if err := xml.Unmarshal([]byte(diagram), &root); err != nil {
		t.Fatalf("Render: invalid XML: %v", err)
	}
	if len(root.Rects) != 3 {
		t.Fatalf("Render: got %d rectangles, want a background and two gates", len(root.Rects))
	}

	rotation, target := root.Rects[1], root.Rects[2]
	if rotation.Width <= svg.DefaultConfig.OpWidth || rotation.X+rotation.Width >= target.X {
		t.Errorf("Render: expected a wider rotation box with a gap before X, got %+v and %+v", rotation, target)
	}

	if got := circuit.Ops[1].(*ir.Gate); got.Name != "CX" || len(got.Modifiers) != 0 {
		t.Errorf("Render changed the original CX gate: %+v", got)
	}
}

func TestRender_reset(t *testing.T) {
	type want struct {
		Width  int
		ResetY []int
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "register",
			text: "reset q; h q; cx q[0],q[1];",
			want: want{
				Width: 220,
			},
		},
		{
			name: "usedAndUnused",
			text: "h q[0]; reset q;",
			want: want{
				Width:  242,
				ResetY: []int{47},
			},
		},
		{
			name: "mixedLayer",
			text: "reset q[0]; h q[1];",
			want: want{
				Width: 164,
			},
		},
		{
			name: "resetOnly",
			text: "reset q;",
			want: want{
				Width: 108,
			},
		},
		{
			name: "afterMeasurement",
			text: "reset q; measure q; reset q;",
			want: want{
				Width:  242,
				ResetY: []int{47, 103},
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			circuit, err := compiler.Compile(`include "stdgates.inc"; qubit[2] q; ` + c.text)
			if err != nil {
				t.Fatal(err)
			}

			layout, err := svg.NewLayout(circuit)
			if err != nil {
				t.Fatal(err)
			}

			before, err := json.Marshal(layout)
			if err != nil {
				t.Fatal(err)
			}

			diagram, err := svg.Render(layout, svg.DefaultConfig)
			if err != nil {
				t.Fatalf("Render(%q): %v", c.text, err)
			}

			var root struct {
				Width int `xml:"width,attr"`
				Text  []struct {
					Y     int    `xml:"y,attr"`
					Label string `xml:",chardata"`
				} `xml:"text"`
			}
			if err := xml.Unmarshal([]byte(diagram), &root); err != nil {
				t.Fatal(err)
			}

			if root.Width != c.want.Width {
				t.Errorf("Render(%q) width = %d, want %d", c.text, root.Width, c.want.Width)
			}

			var positions []int
			for _, text := range root.Text {
				switch text.Label {
				case "RESET":
					positions = append(positions, text.Y)
				case "|0⟩":
					t.Errorf("Render(%q) has an unexpected |0⟩ label", c.text)
				}
			}

			if !slices.Equal(positions, c.want.ResetY) {
				t.Errorf("Render(%q) RESET y = %v, want %v", c.text, positions, c.want.ResetY)
			}

			after, err := json.Marshal(layout)
			if err != nil {
				t.Fatal(err)
			}

			if !bytes.Equal(after, before) {
				t.Errorf("Render(%q) changed layout from %s to %s", c.text, before, after)
			}
		})
	}
}

func TestRender_nilLayout(t *testing.T) {
	diagram, err := svg.Render(nil, svg.DefaultConfig)
	if err == nil || diagram != "" {
		t.Errorf("Render(nil) = (%q, %v), want empty diagram and error", diagram, err)
	}
}

func TestRender_manualLayer(t *testing.T) {
	type want struct {
		Arrows   int
		Meters   int
		Elements []string
	}

	cases := []struct {
		name string
		ops  []ir.Op
		want want
	}{
		{
			name: "reversedMeasurement",
			ops: []ir.Op{
				&ir.Measurement{
					Qubits: []ir.Qubit{0, 1},
					Clbits: []ir.Clbit{1, 0},
				},
			},
			want: want{
				Arrows: 2,
				Meters: 2,
				Elements: []string{
					`<line x1="126" y1="60" x2="126" y2="206"`,
					`<line x1="182" y1="116" x2="182" y2="150"`,
					`<polygon points="126,210 122,204 130,204"`,
					`<polygon points="182,154 178,148 186,148"`,
				},
			},
		},
		{
			name: "discardedMeasurement",
			ops: []ir.Op{
				&ir.Measurement{
					Qubits: []ir.Qubit{0, 1},
				},
			},
			want: want{
				Arrows: 0,
				Meters: 2,
			},
		},
		{
			name: "allQubitBarrier",
			ops: []ir.Op{
				&ir.Barrier{},
			},
			want: want{
				Arrows: 0,
				Meters: 0,
				Elements: []string{
					`<line x1="126" y1="24" x2="126" y2="116"`,
					`stroke-dasharray="4 2"`,
				},
			},
		},
	}

	for _, c := range cases {
		layout, err := svg.NewLayout(&ir.Circuit{
			Qubits: []ir.Wire{
				{Name: "a"},
				{Name: "b"},
			},
			Clbits: []ir.Wire{
				{Name: "c"},
				{Name: "d"},
			},
		})
		if err != nil {
			t.Errorf("%s: NewLayout: %v", c.name, err)
			continue
		}

		layout.NewLayer(c.ops)
		diagram, err := svg.Render(layout, svg.DefaultConfig)
		if err != nil {
			t.Errorf("%s: Render: %v", c.name, err)
			continue
		}

		if got := strings.Count(diagram, "<polygon"); got != c.want.Arrows {
			t.Errorf("%s: Render arrows = %d, want %d", c.name, got, c.want.Arrows)
		}

		if got := strings.Count(diagram, "<path"); got != c.want.Meters {
			t.Errorf("%s: Render meters = %d, want %d", c.name, got, c.want.Meters)
		}

		for _, element := range c.want.Elements {
			if !strings.Contains(diagram, element) {
				t.Errorf("%s: Render missing %q", c.name, element)
			}
		}
	}
}

func TestRender_measurementSizeMismatch(t *testing.T) {
	layout, err := svg.NewLayout(&ir.Circuit{
		Qubits: []ir.Wire{
			{Name: "a"},
			{Name: "b"},
		},
		Clbits: []ir.Wire{
			{Name: "c"},
		},
	})
	if err != nil {
		t.Fatalf("NewLayout: %v", err)
	}

	layout.NewLayer([]ir.Op{
		&ir.Measurement{
			Qubits: []ir.Qubit{0, 1},
			Clbits: []ir.Clbit{0},
		},
	})

	diagram, err := svg.Render(layout, svg.DefaultConfig)
	if err == nil || diagram != "" {
		t.Errorf("Render with mismatched measurement = (%q, %v), want empty diagram and error", diagram, err)
	}
}

func TestRender_measurementSize(t *testing.T) {
	cases := []struct {
		width  int
		height int
	}{
		{
			width:  36,
			height: 36,
		},
		{
			width:  20,
			height: 36,
		},
		{
			width:  54,
			height: 16,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile("qubit q; measure q;")
		if err != nil {
			t.Fatalf("Compile: %v", err)
		}

		layout, err := svg.NewLayout(circuit)
		if err != nil {
			t.Fatalf("NewLayout: %v", err)
		}

		config := svg.DefaultConfig
		config.OpWidth, config.OpHeight = c.width, c.height
		diagram, err := svg.Render(layout, config)
		if err != nil {
			t.Errorf("Render(%dx%d): %v", c.width, c.height, err)
			continue
		}

		var root struct {
			Path struct {
				D string `xml:"d,attr"`
			} `xml:"path"`
		}
		if err := xml.Unmarshal([]byte(diagram), &root); err != nil {
			t.Fatalf("Render: invalid XML: %v", err)
		}

		var x1, y1, rx, ry, x2, y2 int
		if _, err := fmt.Sscanf(root.Path.D, "M %d %d A %d %d 0 0 1 %d %d", &x1, &y1, &rx, &ry, &x2, &y2); err != nil {
			t.Errorf("Render(%dx%d): invalid arc %q: %v", c.width, c.height, root.Path.D, err)
			continue
		}

		x := config.WireStartX + config.WireGap/2
		if x1 <= x || x2 >= x+c.width || x1+x2 != 2*(x+c.width/2) || y1 != y2 || ry >= c.height/2 || rx <= 0 || ry <= 0 {
			t.Errorf("Render(%dx%d): expected centered arc inside box, got %q", c.width, c.height, root.Path.D)
		}
	}
}

func TestRender_xmlEscaping(t *testing.T) {
	config := svg.DefaultConfig
	config.Theme.Background = `url("A&B")`
	config.Theme.WireLabel = "url('c<d')"
	layout := &svg.Layout{
		Wires: []ir.Wire{
			{Name: "a\x01b & <q>"},
		},
	}

	diagram, err := svg.Render(layout, config)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	var root struct {
		Background struct {
			Fill string `xml:"fill,attr"`
		} `xml:"rect"`
		Label struct {
			Fill string `xml:"fill,attr"`
			Text string `xml:",chardata"`
		} `xml:"text"`
	}
	if err := xml.Unmarshal([]byte(diagram), &root); err != nil {
		t.Fatalf("Render: invalid XML: %v", err)
	}

	if got := root.Background.Fill; got != config.Theme.Background {
		t.Errorf("Render background = %q, want %q", got, config.Theme.Background)
	}
	if got := root.Label.Fill; got != config.Theme.WireLabel {
		t.Errorf("Render wire label fill = %q, want %q", got, config.Theme.WireLabel)
	}
	if got, want := root.Label.Text, "a\uFFFDb & <q>"; got != want {
		t.Errorf("Render wire label = %q, want %q", got, want)
	}
}
