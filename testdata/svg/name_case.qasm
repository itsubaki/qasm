OPENQASM 3.0;
include "stdgates.inc";
gate X a { U(0, 0, pi) a; }
gate foo a { U(pi, 0, pi) a; }
gate Foo a { U(0, 0, pi) a; }
def flip(qubit a) { foo a; }
def Flip(qubit a) { Foo a; }
qubit q;

foo q;
Foo q;
flip(q);
Flip(q);
x q;
X q;
