package svg

import "github.com/itsubaki/qasm/ir"

func SVG(circuit *ir.Circuit, config Config) (string, error) {
	layout, err := NewLayout(circuit)
	if err != nil {
		return "", err
	}

	return Render(layout, config)
}
