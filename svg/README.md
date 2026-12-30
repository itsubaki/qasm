# Static circuit diagrams

`qasm -svg`, `svg.SVG` and `svg.NewLayout` resolve the circuit without running the simulator. Both Go functions accept the same `*ir.Circuit` as the executor. A diagram shows the operations on the selected path, including measurements, resets (`RESET`) and barriers. The SVG omits a reset at the start of each qubit wire. Later resets remain visible, and `Layout.Ops()` retains all resets. A `nop` has no visible symbol.

```qasm
include "stdgates.inc";

input float theta;
qubit[3] q;
int offset = 0;
offset += 1;

for int i in [0:1] {
    rx(theta / (i + 1)) q[i + offset];
}
```

This draws two rotations on `q[1]` and `q[2]`. The angle can stay symbolic because it does not affect the wiring.

- The resolver tracks scalar assignments, compound assignments, bit selections, whole arrays and individual array elements. Array slice destinations for ordinary assignments are unsupported. Initialize scalar values explicitly when using them to choose a wire or branch.
- A known `if` or `switch` selects one body. Bounded `for` loops over inclusive ranges, sets and one-dimensional arrays expand in order, including `break`, `continue` and `end`.
- Quantum subroutine calls appear as named boxes. An unconditional `end` stops the diagram, including in nested calls, parameter sizes and cast dimensions. The resolver evaluates conditions that depend only on literals and builtins. If an opaque body may reach `end` on only some paths, diagram generation reports an error. This analysis does not specialize opaque bodies for individual argument values.
- A classical function with a single pure return expression can supply a static value, including calls to other pure functions and reads from readonly arrays. If a pure function short-circuits on a measurement result, its return value can remain symbolic when the wiring is fixed.
- Gate labels retain symbolic expressions. Substitution preserves fixed-width integer and angle types for loop variables, local values and reassigned scalars. When iterating over a partially measured register, a label can refer to the source bit, for example `a[0]`. Repeated local classical wire names receive a suffix such as `b#2` in the diagram.
- Measurements with `=`, `&=`, `|=` and `^=` show the source and destination wires. The diagram omits the classical operator and keeps bits forced to zero by AND or one by OR. Other measured bits become unknown.
- Measurement outcomes are unknown. If a branch, loop bound, wire or control count cannot be determined, resolution returns an error. For example, `bit b = measure q[0]; x q[int(b)];` has no fixed target. The resolver may conservatively reject expressions it cannot prove constant. It never chooses a sample path. `while` loops are unsupported.

## Expansion limit

The default limit is 8,192 (`1 << 13`). It applies independently to iterations across all loops, operations including global phases, wires, pure function calls, and cells materialized in a single array snapshot or reshape. Use `-svg-max-expansion` or `svg.WithMaxExpansion` to change all five limits for one diagram. Any positive integer is valid. Zero or a negative value disables these limits.

```shell
qasm -svg -svg-max-expansion 16384 < circuit.qasm > circuit.svg
```

```go
diagram, err := svg.SVG(circuit, svg.DefaultConfig, svg.WithMaxExpansion(1 << 14))
```

The same option works with `svg.NewLayout(circuit, svg.WithMaxExpansion(1 << 14))`.
Existing direct calls can omit options. Both functions are now variadic. If a callback requires the old function type, wrap the call, for example `func(c *ir.Circuit) (*svg.Layout, error) { return svg.NewLayout(c) }`.
