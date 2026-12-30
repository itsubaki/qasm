// Package gatecheck validates gate counts shared by source and IR consumers.
package gatecheck

import "fmt"

// Control validates one modifier against the operands not already claimed.
func Control(n int64, remaining int) (int, error) {
	if n < 1 || n > int64(remaining) {
		return 0, fmt.Errorf("invalid control count %d", n)
	}

	return int(n), nil
}

func Parameters(name string, got, want int) error {
	if got != want {
		return fmt.Errorf("%s expects %d parameters, got %d", name, want, got)
	}

	return nil
}

func Operands(name string, got, targets, controls int) error {
	if want := targets + controls; got != want {
		return fmt.Errorf("%s expects %d operands, got %d", name, want, got)
	}

	return nil
}
