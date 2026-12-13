package lowering_test

import "testing"

func TestLower_values(t *testing.T) {
	cases := []lowerCase{
		prepareLowerCase(t, lowerCase{
			name: "typed arithmetic",
			text: `include "stdgates.inc";
			int[4] a = 7; a += 2; uint[4] b = 17; float[32] c = 0.3;
			angle[4] d = angle[4]("1000"); qubit q;
			rx(a+int(b)+c+d) q; rz(float(uint[64]("1000000000000000000000000000000000000000000000000000000000000001"))) q;`,
		}),
	}

	for _, c := range cases {
		assertEquivalent(t, c)
	}
}
