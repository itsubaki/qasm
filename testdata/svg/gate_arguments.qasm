OPENQASM 3.0;
gate flipFirst a, b { U(pi, 0, pi) a; }
qubit[3] q;

flipFirst q[0], q[1];
flipFirst q[1], q[0];
ctrl @ flipFirst q[0], q[2], q[1];
