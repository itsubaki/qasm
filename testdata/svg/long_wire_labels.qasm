OPENQASM 3.0;
include "stdgates.inc";
qubit[2] very_long_quantum_register;
bit[2] even_longer_classical_register;

h very_long_quantum_register[0];
cx very_long_quantum_register[0], very_long_quantum_register[1];
even_longer_classical_register = measure very_long_quantum_register;
