OPENQASM 3.0;
include "stdgates.inc";

qubit[2] q;

// -optimize cancels this pair.
h q[0];
h q[0];

// -lower expands the loop. With -optimize, U(0, 0, 0) also disappears.
for int i in [0:1] {
    U(i * pi, 0, 0) q[i];
}
