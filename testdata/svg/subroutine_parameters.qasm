OPENQASM 3.0;
def rotate(float theta, qubit a, float phi) { U(theta, phi, 0) a; }
qubit q;

rotate(0.0, q, 0.0);
rotate(pi, q, 0.0);
rotate(pi, q, pi/2);
