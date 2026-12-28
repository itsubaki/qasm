OPENQASM 3.0;
def flipMiddle(qubit a, qubit b, qubit c) { U(pi, 0, pi) b; }
qubit[4] q;

flipMiddle(q[0], q[1], q[2]);
flipMiddle(q[0], q[1], q[3]);
flipMiddle(q[0], q[2], q[3]);
flipMiddle(q[2], q[1], q[0]);
