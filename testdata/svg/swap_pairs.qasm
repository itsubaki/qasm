OPENQASM 3.0;
include "stdgates.inc";
qubit[4] q;

// Adjacent pairs, then interleaved pairs.
swap q[0], q[1];
swap q[2], q[3];
barrier q;
swap q[0], q[2];
swap q[1], q[3];
barrier q;

// Reversed targets, with and without a control.
swap q[3], q[0];
cswap q[1], q[3], q[0];
