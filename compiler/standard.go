package compiler

// Mathematical definitions of the OpenQASM 3 standard gates, expressed using
// U, gphase, and gate modifiers. See https://openqasm.com/language/standard_library.html.
const standardGates = `
gate p(a) q { U(0, 0, a) q; }
gate x q { U(pi, 0, pi) q; gphase(-pi/2); }
gate y q { U(pi, pi/2, pi/2) q; gphase(-pi/2); }
gate z q { p(pi) q; }
gate h q { U(pi/2, 0, pi) q; gphase(-pi/4); }
gate s q { p(pi/2) q; }
gate sdg q { inv @ s q; }
gate t q { p(pi/4) q; }
gate tdg q { inv @ t q; }
gate rx(a) q { U(a, -pi/2, pi/2) q; gphase(-a/2); }
gate ry(a) q { U(a, 0, 0) q; gphase(-a/2); }
gate rz(a) q { U(0, 0, a) q; gphase(-a/2); }
gate sx q { pow(0.5) @ x q; }
gate cx c, t { ctrl @ x c, t; }
gate cy c, t { ctrl @ y c, t; }
gate cz c, t { ctrl @ z c, t; }
gate cp(a) c, t { ctrl @ p(a) c, t; }
gate crx(a) c, t { ctrl @ rx(a) c, t; }
gate cry(a) c, t { ctrl @ ry(a) c, t; }
gate crz(a) c, t { ctrl @ rz(a) c, t; }
gate ch c, t { ctrl @ h c, t; }
gate swap a, b { cx a, b; cx b, a; cx a, b; }
gate ccx a, b, t { ctrl(2) @ x a, b, t; }
gate cswap c, a, b { ctrl @ swap c, a, b; }
gate cu(a, b, d, g) c, t { p(g-a/2) c; ctrl @ U(a, b, d) c, t; }
gate CX c, t { cx c, t; }
gate phase(a) q { p(a) q; }
gate cphase(a) c, t { ctrl @ phase(a) c, t; }
gate id q { U(0, 0, 0) q; }
gate u1(a) q { p(a) q; }
gate u2(a, b) q { gphase(-(a+b+pi/2)/2); U(pi/2, a, b) q; }
gate u3(a, b, d) q { gphase(-(a+b+d)/2); U(a, b, d) q; }
`
