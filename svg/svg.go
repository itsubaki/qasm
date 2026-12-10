package svg

import "github.com/itsubaki/qasm/compiler"

func SVG(text string, config Config) (string, error) {
	circuit, err := compiler.Compile(text)
	if err != nil {
		return "", err
	}

	layout, err := NewLayout(circuit)
	if err != nil {
		return "", err
	}

	return Render(layout, config)
}
