package lowering_test

import "testing"

func TestLower_expressions(t *testing.T) {
	cases := []lowerCase{
		prepareLowerCase(t, lowerCase{
			name: "functions",
			text: `include "stdgates.inc";
			def twice(float a) -> float { return a*2; }
			def rotate(qubit[2] q, float a) { rx(twice(a)) q; }
			qubit[2] q; rotate(q, pi/7);`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "recursive classical function",
			text: `def factorial(int n) -> int {
			if (n <= 1) { return 1; } return n*factorial(n-1); }
			qubit q; U(pi/factorial(4), 0, 0) q;`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "math",
			text: `qubit q; float a = sin(pi/4)+cos(pi/3)+tan(0)+sqrt(4)+exp(0)+log(1);
			float b = arcsin(0)+arccos(1)+arctan(1)+ceiling(0.2)+floor(1.9)+mod(2.5, 2.0);
			int c = (2**3) + (1<<2) + (8>>2) + (~1 & 3) + mod(7, 3);
			if (!(a < 0) && b >= 0 || false) { U(a+b+c, 0, 0) q; }`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "short circuit",
			text: `qubit q; bit m = measure q;
			if (false && m) { U(pi, 0, pi) q; }
			if (true || m) { U(pi/2, 0, pi) q; }`,
		}),
	}

	for _, c := range cases {
		assertEquivalent(t, c)
	}
}
