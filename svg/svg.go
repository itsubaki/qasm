package svg

import "github.com/itsubaki/qasm/ir"

func SVG(circuit *ir.Circuit, config Config, options ...Option) (string, error) {
	layout, err := NewLayout(circuit, options...)
	if err != nil {
		return "", err
	}

	return Render(layout, config)
}
