package svg

import (
	"encoding/xml"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/svg/internal/resolver"
)

const resetLabel = "RESET"

type Config struct {
	WireGap    int
	WireStartX int
	WireStartY int
	OpWidth    int
	OpHeight   int
	OpRX       int
	FontSize   int
	Theme      Theme
}

var DefaultConfig = Config{
	WireGap:    56,
	WireStartX: 80,
	WireStartY: 42,
	OpWidth:    36,
	OpHeight:   36,
	OpRX:       8,
	FontSize:   13,
	Theme:      Paper,
}

// Non-ASCII identifiers may use a full-width fallback font.
func textWidth(text string, fontSize int) int {
	var narrow, wide int
	for _, r := range text {
		if r < utf8.RuneSelf {
			narrow++
		} else {
			wide++
		}
	}

	return narrow*(fontSize*2+2)/3 + wide*fontSize
}

func (l *Layout) argumentWidth(op ir.Op, qubits []ir.Qubit, fontSize int) int {
	// Swapping the two targets has the same effect in either order.
	if gate, ok := op.(*ir.Gate); ok && l.display[gate].Swap {
		return 0
	}

	for i, q := range qubits {
		if q != qubits[0]+ir.Qubit(i) {
			// Allow for the widest argument number and a gap before the name.
			digits := len(strconv.Itoa(len(qubits) - 1))
			return (digits + 1) * (fontSize*2 + 2) / 3
		}
	}

	return 0
}

func argumentLabel(b *strings.Builder, x, y, index, fontSize int, color string) {
	fmt.Fprintf(b, `<text x="%d" y="%d" dominant-baseline="central" fill="%s" font-family="monospace" font-size="%d" class="argument-label">%d</text>`, x+5, y, color, fontSize, index)
}

// EscapeText also replaces characters that cannot appear in XML 1.0.
func escapeXML(text string) string {
	var b strings.Builder
	// Writing to a strings.Builder never fails.
	_ = xml.EscapeText(&b, []byte(text))
	return b.String()
}

// Hide a reset only when it is the first operation on that wire.
// Keep the original layout intact, including its operation count.
func (l *Layout) visibleLayers() [][]ir.Op {
	seen := make(map[ir.Qubit]bool)
	layers := make([][]ir.Op, 0, len(l.Layers))
	for _, layer := range l.Layers {
		var ops []ir.Op
		for _, op := range layer.Ops {
			switch o := op.(type) {
			case *ir.Reset:
				var targets []ir.Qubit
				for _, id := range o.Qubits {
					if seen[id] {
						targets = append(targets, id)
					}

					seen[id] = true
				}

				if len(targets) == 0 {
					continue
				}

				op = &ir.Reset{
					Qubits: targets,
				}
			case *ir.Measurement:
				if o != nil {
					for _, id := range o.Qubits {
						seen[id] = true
					}
				}
			case *ir.Gate, *resolver.Subroutine:
				for _, id := range op.QubitIDs() {
					seen[id] = true
				}
			}

			ops = append(ops, op)
		}

		if len(ops) > 0 || len(layer.Ops) == 0 {
			layers = append(layers, ops)
		}
	}

	return layers
}

func Render(layout *Layout, config Config) (string, error) {
	if layout == nil {
		return "", fmt.Errorf("nil layout")
	}

	config.Theme = config.Theme.escaped()
	var phaseLabel string
	if len(layout.GlobalPhases) > 0 {
		phaseLabel = "Global phase: " + strings.Join(layout.GlobalPhases, "; ")
		config.WireStartY += config.FontSize + 16
	}

	// Keep the configured margin as a minimum for right-aligned wire labels.
	for _, wire := range layout.Wires {
		labelWidth := textWidth(wire.Label(), config.FontSize)
		config.WireStartX = max(config.WireStartX, labelWidth+16)
	}

	// Grow only columns that need extra space for their labels.
	width := config.WireStartX + config.WireGap/2
	layers := layout.visibleLayers()
	widths := make([]int, len(layers))
	for i, ops := range layers {
		widths[i] = config.OpWidth
		var arrows int
		for _, op := range ops {
			var label string
			var qubits []ir.Qubit
			switch op := op.(type) {
			case *ir.Measurement:
				if op == nil || len(op.Qubits) == 0 {
					return "", fmt.Errorf("measurement has no qubits")
				}
				if len(op.Clbits) != 0 && len(op.Clbits) != len(op.Qubits) {
					return "", fmt.Errorf("measurement size mismatch: qubits=%d, bits=%d", len(op.Qubits), len(op.Clbits))
				}

				arrows += len(op.Clbits)
				continue
			case *ir.Reset:
				label = resetLabel
				qubits = op.Qubits
			case *ir.Gate:
				targets, err := op.Targets()
				if err != nil {
					return "", err
				}

				qubits = targets
				label = layout.gateLabel(op)
			case *resolver.Subroutine:
				label = op.Name
				qubits = op.Qubits
			default:
				continue
			}

			widths[i] = max(widths[i], layout.argumentWidth(op, qubits, config.FontSize)+textWidth(label, config.FontSize)+12)
		}

		// A manual layer can contain several measurement destinations.
		// Give each pair a separate column so arrows never overlap.
		width += max(1, arrows)*config.WireGap + widths[i] - config.OpWidth
	}

	if phaseLabel != "" {
		width = max(width, textWidth(phaseLabel, config.FontSize)+32)
	}

	height := config.WireStartY + len(layout.Wires)*config.WireGap

	// svg
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d">`,
		width,
		height,
		width,
		height,
	)

	fmt.Fprintf(&b, `<rect x="0" y="0" width="%d" height="%d" fill="%s"/>`,
		width,
		height,
		config.Theme.Background,
	)

	// style
	b.WriteString(`<style>`)
	fmt.Fprintf(&b, `.gate-label { font-family: ui-monospace, monospace; font-size: %dpx; font-weight: 600; }`, config.FontSize)
	fmt.Fprintf(&b, `.wire-label { font-family: ui-monospace, monospace; font-size: %dpx; font-weight: 500; }`, config.FontSize)
	b.WriteString(`</style>`)

	if phaseLabel != "" {
		fmt.Fprintf(&b, `<text x="16" y="%d" fill="%s" class="wire-label">%s</text>`,
			config.FontSize+12,
			config.Theme.Text,
			escapeXML(phaseLabel),
		)
	}

	// wires
	for i, w := range layout.Wires {
		y := config.WireStartY + i*config.WireGap
		fmt.Fprintf(&b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="%s" stroke-width="2" />`,
			config.WireStartX,
			y,
			width,
			y,
			config.Theme.Wire,
		)

		fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="end" fill="%s" class="wire-label">%s</text>`,
			config.WireStartX-8,
			y+5,
			config.Theme.WireLabel,
			escapeXML(w.Label()),
		)
	}

	// ops
	x := config.WireStartX + config.WireGap/2
	for i, ops := range layers {
		opWidth := widths[i]
		var arrows int
		for _, op := range ops {
			switch o := op.(type) {
			case *ir.Reset:
				for _, id := range o.Qubits {
					y := config.WireStartY + int(id)*config.WireGap
					operationBox(&b, config, x, y, opWidth, 0, 0, resetLabel)
				}
			case *ir.Gate:
				controls, err := o.Controls()
				if err != nil {
					return "", err
				}

				targets := o.Qubits[len(controls):]
				if len(o.Qubits) > 1 {
					top := config.WireStartY + int(slices.Min(o.Qubits))*config.WireGap
					bottom := config.WireStartY + int(slices.Max(o.Qubits))*config.WireGap
					fmt.Fprintf(&b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="%s" stroke-width="2" />`,
						x+opWidth/2, top, x+opWidth/2, bottom, config.Theme.GateStroke)
				}

				for _, c := range controls {
					y := config.WireStartY + int(c.Qubit)*config.WireGap
					if c.Negative {
						fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="6" fill="%s" stroke="%s" stroke-width="2" />`,
							x+opWidth/2, y, config.Theme.Background, config.Theme.GateStroke)
					} else {
						fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="6" fill="%s" />`,
							x+opWidth/2, y, config.Theme.GateStroke)
					}
				}

				// operation box
				padding := layout.argumentWidth(o, targets, config.FontSize)
				for index, t := range targets {
					y := config.WireStartY + int(t)*config.WireGap

					operationBox(&b, config, x, y, opWidth, padding, index, layout.gateLabel(o))
				}
			case *resolver.Subroutine:
				// operation box
				minY, maxY := o.Qubits[0], o.Qubits[0]
				for _, t := range o.Qubits {
					minY, maxY = min(minY, t), max(maxY, t)
				}

				topY := config.WireStartY + int(minY)*config.WireGap
				bottomY := config.WireStartY + int(maxY)*config.WireGap
				centerY := (topY + bottomY) / 2
				height := (bottomY - topY) + config.OpHeight

				fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" rx="%d" fill="%s" stroke="%s" stroke-width="2" />`,
					x,
					centerY-height/2,
					opWidth,
					height,
					config.OpRX,
					config.Theme.SubFill,
					config.Theme.SubStroke,
				)

				padding := layout.argumentWidth(o, o.Qubits, config.FontSize)
				if padding > 0 {
					for index, wire := range o.Qubits {
						y := config.WireStartY + int(wire)*config.WireGap
						argumentLabel(&b, x, y, index, config.FontSize, config.Theme.SubStroke)
					}
				}

				fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="middle" fill="%s" class="gate-label">%s</text>`,
					x+(opWidth+padding)/2,
					centerY+config.OpHeight/2-13,
					config.Theme.Text,
					escapeXML(o.Name),
				)
			case *ir.Measurement:
				radius := min(10, (opWidth-4)/2, (config.OpHeight-4)/2)
				if radius < 1 {
					return "", fmt.Errorf("measurement box too small: %dx%d", opWidth, config.OpHeight)
				}

				for index, w := range o.Qubits {
					left := x
					if len(o.Clbits) > 0 {
						left += arrows * config.WireGap
					}

					center := left + opWidth/2
					y := config.WireStartY + int(w)*config.WireGap
					if len(o.Clbits) > 0 {
						ty := config.WireStartY + (layout.numQubits+int(o.Clbits[index]))*config.WireGap

						fmt.Fprintf(&b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="%s" stroke-width="2" />`,
							center, y+config.OpHeight/2, center, ty-4, config.Theme.MeasureStroke)

						fmt.Fprintf(&b, `<polygon points="%d,%d %d,%d %d,%d" fill="%s" />`,
							center, ty, center-4, ty-6, center+4, ty-6, config.Theme.MeasureStroke)
						arrows++
					}

					fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" rx="%d" fill="%s" stroke="%s" stroke-width="2" />`,
						left, y-config.OpHeight/2, opWidth, config.OpHeight, config.OpRX,
						config.Theme.MeasureFill, config.Theme.MeasureStroke)

					fmt.Fprintf(&b, `<path d="M %d %d A %d %d 0 0 1 %d %d" fill="none" stroke="%s" stroke-width="2" />`,
						center-radius, y, radius, radius, center+radius, y, config.Theme.MeasureStroke)

					fmt.Fprintf(&b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="%s" stroke-width="2" />`,
						center, y, center+radius*3/5, y-radius, config.Theme.MeasureStroke)
				}
			case *ir.Barrier:
				if o == nil {
					return "", fmt.Errorf("nil barrier")
				}

				wires := slices.Clone(o.Qubits)
				if len(wires) == 0 {
					if layout.numQubits == 0 {
						continue
					}

					wires = make([]ir.Qubit, layout.numQubits)
					for id := range wires {
						wires[id] = ir.Qubit(id)
					}
				} else {
					slices.Sort(wires)
				}

				start, prev := wires[0], wires[0]
				for i := 1; i <= len(wires); i++ {
					if i == len(wires) || wires[i] != prev+1 {
						y1 := config.WireStartY + int(start)*config.WireGap
						y2 := config.WireStartY + int(prev)*config.WireGap

						fmt.Fprintf(&b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="%s" stroke-width="2" stroke-dasharray="4 2" />`,
							x+opWidth/2,
							y1-config.OpHeight/2,
							x+opWidth/2,
							y2+config.OpHeight/2,
							config.Theme.BarrierStroke,
						)

						if i < len(wires) {
							start, prev = wires[i], wires[i]
						}

						continue
					}

					prev = wires[i]
				}
			}
		}

		// next layer
		x += max(1, arrows)*config.WireGap + opWidth - config.OpWidth
	}

	b.WriteString(`</svg>`)
	return b.String(), nil
}

func operationBox(b *strings.Builder, config Config, x, y, opWidth, padding, index int, label string) {
	fmt.Fprintf(b, `<rect x="%d" y="%d" width="%d" height="%d" rx="%d" fill="%s" stroke="%s" stroke-width="2"/>`,
		x,
		y-config.OpHeight/2,
		opWidth,
		config.OpHeight,
		config.OpRX,
		config.Theme.GateFill,
		config.Theme.GateStroke,
	)

	if padding > 0 {
		argumentLabel(b, x, y, index, config.FontSize, config.Theme.GateStroke)
	}

	fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle" fill="%s" class="gate-label">%s</text>`,
		x+(opWidth+padding)/2,
		y+config.OpHeight/2-13,
		config.Theme.Text,
		escapeXML(label),
	)
}
