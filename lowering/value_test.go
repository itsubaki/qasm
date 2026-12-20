package lowering_test

import "testing"

func valueCases(t *testing.T) []lowerCase {
	t.Helper()

	return []lowerCase{
		prepareLowerCase(t, lowerCase{
			name: "typed arithmetic",
			text: `include "stdgates.inc";
			int[4] a = 7; a += 2; uint[4] b = 17; float[32] c = 0.3;
			angle[4] d = angle[4]("1000"); qubit q;
			rx(a+int(b)+c+d) q; rz(float(uint[64]("1000000000000000000000000000000000000000000000000000000000000001"))) q;`,
		}),
	}
}
