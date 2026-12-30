# qasm

[![PkgGoDev](https://pkg.go.dev/badge/github.com/itsubaki/qasm)](https://pkg.go.dev/github.com/itsubaki/qasm)
[![tests](https://github.com/itsubaki/qasm/workflows/tests/badge.svg)](https://github.com/itsubaki/qasm/actions)

A quantum computing simulator for OpenQASM.

## Bit ordering

This simulator uses big-endian bit ordering to match [itsubaki/q](https://github.com/itsubaki/q): register index `0` is the most significant bit, shown on the left in bitstrings and state output. Classical register indexing and integer conversions follow this convention, which is the reverse of the [OpenQASM specification's little-endian ordering](https://openqasm.com/language/types.html#casting-from-bit).

```qasm
bit[2] b = "00";
b[0] = true;             // b is "10"
uint[2] n = uint[2](b);  // n is 2 (OpenQASM little-endian ordering would give 1)
```

## Installation

```shell
go install github.com/itsubaki/qasm@latest
```

```shell
% qasm -help
Usage of qasm:
  -f string
        filepath
  -format
        Format the input as OpenQASM source
  -include-stdgates
        Automatically include stdgates.inc in REPL mode
  -lex
        Lex the input into a sequence of tokens
  -max-qubits int
        Maximum number of qubits (0 or less for unlimited)
  -parse
        Parse the input and convert it into an AST (abstract syntax tree)
  -repl
        REPL(read-eval-print loop) mode
  -svg
        Render the circuit as an SVG
  -svg-max-expansion int
        SVG expansion limit per category (0 or less for unlimited) (default 8192)
  -theme string
        SVG theme (paper/cyber) (default "paper")
  -top int
        top results (default -1)
  -validate
        Check syntax only, without resolving names or executing the input
  -verbose
        Enable verbose output
```

## Examples

```shell
% qasm < testdata/bell.qasm
[00] ( 0.7071 0.0000i): 0.5000
[11] ( 0.7071 0.0000i): 0.5000
```

The REPL automatically executes `OPENQASM 3.0;` on startup. With `--include-stdgates`, it also executes `include "stdgates.inc";` on startup and after `:reset`.

```shell
% qasm -repl --include-stdgates
qasm> OPENQASM 3.0;
qasm> include "stdgates.inc";
qasm> 
qasm> qubit[2] q;
qasm> h q[0];
qasm> cx q[0], q[1];
qasm> 
qasm> :print
--- STATE ---
[00] ( 0.7071 0.0000i): 0.5000
[11] ( 0.7071 0.0000i): 0.5000
--- ENVIRONMENT ---
const     : map[]
variable  : map[]
bit       : map[]
bit[]     : map[]
qubit     : map[]
qubit[]   : map[q:[0 1]]
gate      : [CX ccx ch cp cphase crx cry crz cswap cu cx cy cz h id p phase rx ry rz s sdg swap sx t tdg u1 u2 u3 x y z]
subroutine: []
```

```shell
% qasm -repl
qasm> OPENQASM 3.0;
qasm> 
qasm> const float ratio = pi;
qasm> float n = 2;
qasm> if (n > 0) { n = n*ratio; }
qasm> 
qasm> :print
--- STATE ---
--- ENVIRONMENT ---
const     : map[ratio:3.141592653589793]
variable  : map[n:6.283185307179586]
bit       : map[]
bit[]     : map[]
qubit     : map[]
qubit[]   : map[]
gate      : []
subroutine: []
```

```shell
% qasm -svg --theme cyber < testdata/svg/shor15.qasm > testdata/svg/shor15.svg
```

![circuit](https://raw.githubusercontent.com/itsubaki/qasm/refs/heads/main/testdata/svg/shor15.svg)

See [Static circuit diagrams](svg/README.md) for supported operations, symbolic parameters, and expansion limits.

## Verification

Run `make qa` for the full test suite, static checks, and bounded fuzzing.
See the [audit plan and verification log](tools/qa/AUDIT.md) for scope, known ambiguities, and reproduction steps.
