# Continuous audit

The original baseline is `de31a2b`. This audit covers behavior agreed upon by the README, the bundled `grammar/*.g4` files, public API comments, and existing tests. Full conformance to external standards is outside its scope.

## Current contract

- The lexer and parser follow `qasm3Lexer` and `qasm3Parser`. The CLI's `-validate` flag checks syntax only. Formatting preserves comments, literals, and explicit line breaks without evaluating expressions. Formatting the result again must leave it unchanged.
- The compiler accepts a subset of programs with no version or with version 3, 3.0, or 3.1. It resolves names, scopes, arguments, and includes, then validates structured IR. It bundles `stdgates.inc`. Tests distinguish parsing from compilation for annotations and unsupported statements.
- Coverage includes qubits, bits, legacy registers, classical variables and constants, inputs and outputs, arrays, aliases, casts, functions, and gates. Execution also checks constant widths and operand types. As documented in the README, index 0 denotes the most significant bit. Ranges include both endpoints. Negative array and integer-word indices and negative range endpoints count from the end. A single negative register index and a zero step are invalid.
- Control-flow coverage includes blocks, `if`, `switch`, `for`, `while`, `break`, `continue`, `return`, and `end`. Circuit coverage includes modifiers, broadcasting, measurement, reset, barrier, and nop. A session rolls back a failed fragment. It cannot restore randomness consumed from an external source. Compare SVG output where the wiring can be resolved statically.

### Static diagram contract (U3 resolved)

The [static diagram contract](../../README.md#static-circuit-diagrams) requires fixed wiring and a statically selected path. Measurement outcomes must never be sampled for layout. Reject an unresolved path, even if a particular execution happens to take a drawable path. A conservative rejection outside the supported cases is a limitation. A successful diagram with incorrect targets, missing resets or an incorrectly selected branch is a defect.

`TestNewLayout_staticControlFlow` checks ordered wire IDs against independent expectations, checks the final executor state and verifies that the IR is unchanged. `TestResolve` checks selected gate names. Rendering tests cover reset symbols and loop-dependent labels.

### Open specification questions

| ID | Question |
|---|---|
| U1 | Should the internal helper `value.Pow(0, 0)`, which returns 0, agree with the language expression `0**0`, which returns 1? |
| U2 | Which syntax restrictions, if any, should depend on the declared version? |

Keep these questions open until a decision is made. Current behavior alone does not establish a rule.

## Procedure

1. Compare `go list ./...` with the checklist below. Revisit changed packages and their dependencies. Each check mark covers the representative conditions listed on that line.
2. Run `make qa` for the full suite including the root package, vet, and 3,000 fuzz executions each for generated programs and matrix powers. Generated programs cannot read files. Widths, operation counts, and qubit counts are bounded. Go's exploration order varies. On failure, save the printed `-run` command and the input from `testdata/fuzz`.
3. Classify findings as confirmed bugs (B), suspected bugs (S), or open specification questions (U). Record the minimal input, expected behavior and rationale, observation, cause, impact, and regression test. Group symptoms by cause. Leave behavior unchanged when a specification decision is needed.
4. For each confirmed bug, run the focused regression first and verify that it fails. After the fix, rerun the regression, the full suite, and the full fuzz budget. Restart the budget after any anomaly. Close an iteration when every checklist line has been reviewed, all checks pass, and no confirmed bugs or new anomalies remain. Update the results and remaining scope.

## Coverage and evidence

The evidence lives in package-level `*_test.go` files and [tools/qa](./).

- [x] Root `main` and `internal/scan` — long lines, REPL reset, CLI input and output
- [x] `grammar`, `gen/parser`, `listener`, and `parser` — lexing, parsing, error locations
- [x] `formatter` — comments, operators, idempotence, recompilation
- [x] `compiler` — declarations, versions, includes, standard gates, sessions
- [x] `ir` — structural validation, cloning, equality, invalid references
- [x] `internal/constant` — widths, constant dependencies, casts
- [x] `angle` and `internal/value` — angles, numbers, built-ins, bit operations, width limits, inferred types
- [x] `internal/index` and `internal/semantic` — selections, broadcasting, array shapes, static checks
- [x] `internal/eval` and `internal/gatecheck` — evaluation order, sizes, control counts, gate arity through callers
- [x] `executor` — control flow, arrays, measurement, modifiers, matrices, resource limits, session rollback
- [x] `internal/resolver` — arrays, operands, scopes, assignments, bounded expansion, static branches and read-only targets
- [x] `svg` — layout, themes, labels, resets and output
- [x] `tools/qa` — comparisons across processing stages, independent calculations, generated programs, regressions

## Findings

### B1 — Loss of low bits when converting a bit vector to float64 (fixed)

The following Go snippet reproduces the issue using `internal/value`.

```go
bits := make([]bool, 55)
bits[0], bits[53], bits[54] = true, true, true
got, err := value.Number(bits)
```

- Directly converting the same integer with `float64(uint64(1)<<54 + 3)` gives 18014398509481988. The previous result was 18014398509481984 with no error.
- Rounding after each bit made it impossible to tell that the last 1 moved the value past the midpoint. The conversion now accumulates up to 64 bits using the existing integer conversion and longer inputs using `big.Int`, then rounds once. Values at or above 2^1024 still yield positive infinity. Integer storage remains bounded even with many leading zeros.
- This affected callers of `value.Number` with large `[]bool` values and dependent numeric operations. The executor rejects direct register-to-float casts, so the audit did not establish a direct QASM cast failure.
- Before the fix, `go test ./internal/value -run TestNumberBitRounding -count=1` failed six cases across widths 64, 65, and 128. All passed afterward. `TestNumberWideBits` also checks 2^64, 2^1023, and 2^1024.

The initial iteration closed with no unresolved B or S findings. The generator's expectation for `b[-1]` was corrected to match the register-index rule in `executor.indices`. U1–U2 remain open. The documentation for `executor.Execute` excludes complex numbers, timing types, and explicit gate durations.

### Follow-up findings from fc44bd9

Inputs are in [program_test.go](program_test.go) and [internal/value/type_test.go](../../internal/value/type_test.go). The tests below failed before their respective fixes.

| ID | Reproduction and observation | Cause and expected behavior | Regression |
|---|---|---|---|
| B2 | Forward an array and its bit row through another call. A parameter size writes through one alias before reading the other. SVG drew the flip on q[0] while execution flipped q[1]. | A temporary array detached the row from its original storage. Compose the slice with its original reference. When a write makes the wire unknown, SVG must reject the layout. | `TestNewLayout_bitViews` — forwardRegister, forwardRow, forwardSlice |
| B3 | With `a = angle[3](pi/2)`, a switch on `((2**i)*a)/a` rejected i = 1. A switch on `(2**i)*a` passed static checks even though neither outcome is integral. | Inference replaced an angle or float with an integer or float. Preserve the concrete kind and width of the non-floating outcome. The ratio can be an integer, and the product alone cannot. | `TestExecute_angleAfterPower` and `TestExecute_staticErrors` |
| B4 | Shifting `2**f(q)` by a sized count and casting to bit[3] passed SVG validation when f returned an unsized integer. | Shifts skipped width promotion for uncertain powers. For a valid integer shift the result has width 64 here, so both consumers must report a width mismatch. | `TestExecute_staticErrors` — leftShiftAfterPower, rightShiftAfterPower |
| B5 | Initialize a register to `"01"`, measure bit 0, and use bit 1 as a wire index. SVG lost the known 1. Equal-width signedness changes and array casts could lose it too. | Initialization discarded known bits and casts discarded partial writes. Preserve unchanged bit positions through copies and compatible casts. Invalidate only the written positions. | `TestNewLayout_bitViews` — initializedRegister, changeSignedness, signedArrayCast, bitArrayCast, measuredBit, copyBeforeMeasurement, initializedValue, disjointMutableSlice |
| B6 | `value.BinaryType("unknown", x, x)` returned an integer type for integer operands. | Unknown operators fell through to integer promotion. Reject them consistently with `value.Binary`. The parser cannot generate this operator. | `TestBinaryType_unsupportedOperator` in `internal/value` |
| B7 | Pass a bit[2] value into a function and forward `b[1:1]` as a one-bit array. SVG panicked when reading index 1 of the one-element slice. | The original index was applied to the slice twice. Read from the original register and apply the selection once. The flip must target q[1]. | `TestNewLayout_bitViews` — sliceByValue |

### Follow-up findings from e8a0258

The cases in [TestNewLayout_bitViews](program_test.go) check the final executor state and either the SVG wire IDs or a specific error. [Resolver array tests](../../internal/resolver/array_test.go) also cover temporary storage, forwarded registers and masks on array rows.

| ID | Observation | Expected behavior | Representative cases |
|---|---|---|---|
| B8 | A cast dimension mutated the source register after SVG had read it. The same issue affected slices and forwarded parameters. | Evaluate indices once and read the original storage after the dimension expressions. Reject an unknown target and retain known bits outside the write. | castRegisterAfterWrite, castReverseAfterWrite, castDisjointBit, castForwardedSlice |
| B9 | A mutable parameter referred to a row of a temporary array. Writes invalidated an empty variable. | B58 supersedes the original copy behavior. Mutable parameters now require a backing variable. | temporaryArrayRow, temporaryRowCopy |
| B10 | SVG discarded an initialized scalar bit, including one copied from a partially measured register. | Keep its value until it is written. | scalarBit, scalarCopy, measuredScalar |
| B11 | Measuring one bit of a sized integer or angle discarded all positions. | Use the word's encoding to retain the other positions. | signedWord, unsignedWord, angleWord |

Bitwise regression cases also cover inversion, AND, OR and XOR on partially measured vectors. AND with zero and OR with one determine an output bit even when the other input is unknown. XOR requires two known inputs.

### Follow-up findings from f2ded01

A mask can make a function's return value irrelevant to an index. The function still runs and can change the indexed storage. The regressions in [program_test.go](program_test.go) check both effects independently.

| ID | Observation | Expected behavior | Representative cases |
|---|---|---|---|
| B12 | SVG read a register or word before a subscript changed it. The executor flipped q[1] while SVG drew the gate on q[0]. | Evaluate each subscript once, then read the selected cells from current storage. Keep known bits outside a mutable slice. | `TestNewLayout_bitViews` — registerIndexWrite, projectedIndexWrite, rowIndexWrite, nestedWordIndex, rangeStart, rangeStep, rangeStop, disjointIndexWrite |
| B13 | SVG evaluated the measurement source before the destination. It could reverse two calls or measure the wrong qubit. | Capture the destination before evaluating the source. Invalidate the destination only after reading the source. Check the executor's classical result, operation order and both measurement wire IDs. | `TestNewLayout_measurementOrder` — bothIndices, captureTargetBeforeSource, sourceReadsDestination and `TestNewLayout_bitViews` — measurementSourceAfterWrite |

The bit tests cover scalar masks, partially measured integers and angles, zero fill, signed right shifts and an unknown sign bit. [Array tests](../../internal/resolver/array_test.go) check that nested reversed measurements preserve untouched positions and invalidate written ones.

### Follow-up findings from de51661

| ID | Observation | Expected behavior | Representative cases |
|---|---|---|---|
| B14 | A cast dimension changed a projected bit row. SVG kept the old value for destinations such as `array[int,n]` and drew the flip on q[0] instead of q[1]. | Revisit the captured source after evaluating the dimensions, before converting its elements. Keep word slices as copies and retain bits outside the write. | `TestNewLayout_arrayCastViews`, `disjointConvertedView`, `wordCopyBeforeCastSize` |

The [cast matrix](program_test.go) crosses eight sources, six destination types and three slices. In the 90 original cases SVG previously selected 45 incorrect wires. In the 54 cases involving a measurement and shift it selected another 30 incorrect wires. Each case checks executor state 2 and requires a static-number error from SVG. The separate disjoint and copy cases check the exact wire IDs of successful layouts.

The integer cases cover literal masks, unequal widths, truncation, sign extension and zero extension. They include partially measured cells and a whole mutable array whose widened unsigned elements have known high bits. Tests also check that an unknown sign bit stays unknown.

### Follow-up findings from 4656475

In each case below, the executor selected a fixed wire but SVG rejected the layout. The [bit view tests](program_test.go) exercise both measurement outcomes and check that a genuinely variable destination still fails.

| ID | Observation | Expected behavior | Representative cases |
|---|---|---|---|
| B15 | A bit vector lost its known positions on conversion to an unsized integer. | Zero-extend the vector and preserve the low bits. | `bitsToUint`, `bitsToInt`, `unknownLow` |
| B16 | An unsized integer lost its known positions on conversion to a bit vector. | Keep the requested low bits in scalar and array casts. | `uintToBits`, `unknownHigh`, `unsizedArrayRoundTrip` |
| B17 | A runtime index hid the high zero of every widened unsigned cell. | Keep bits shared by all candidates, accounting for writes. | `dynamicCell`, `differentCells`, `commonBitOverwritten` |
| B18 | Unary plus discarded partially known values. | Preserve the operand's bits. | `positiveWord`, `unknownPositive` |
| B19 | A bool cast lost a known one in a partially measured word. | A known one proves the value is nonzero. | `nonzeroWord`, `maybeZero`, `nonzeroArrayCell` |

### Follow-up findings from f22c6b2

[Equivalent expressions](program_test.go) checks both measurement outcomes against independently chosen target wires and executor states. The bit view cases also verify that a skipped call emits no operation and a required call runs exactly once.

| ID | Observation | Expected behavior | Representative cases |
|---|---|---|---|
| B20 | A runtime row lost its contents before the next index or copy. | Resolve chained indices against current storage and respect later writes. | `row`, `rowCopy`, `bitRow`, `runtimeRowChanged` |
| B21 | Equal boolean cells produced an unknown result. | Keep a shared true or false and reject mixed values. | `booleanCells`, `zeroCells`, `differentTruthValues` |
| B22 | Logical operators missed a known nonzero operand. | Share truth evaluation with casts and preserve short-circuit order. | `nonzeroSkipsCall`, `nonzeroRunsCallOnce`, `negation` |
| B23 | A scalar bit cast ignored a known one in an unsized integer. | Test truth for scalar bits and extract low bits for vectors. | `nonzero`, `negation`, `unknownScalarBit` |
| B24 | An angle with a known one was treated as possibly zero. | A nonzero encoding proves the angle is nonzero. | `angle` |
| B25 | The values 1 and 2 shared no set bit, losing their common truth. | Track nonzero separately and discard it on writes or narrowing. | `booleanCells`, `mixedTruth`, `narrowingMayProduceZero` |

### Follow-up findings from a77aca0

The [equivalent expression cases](program_test.go) check executor probabilities and SVG wire IDs for both selector values. Negative cases in [the array tests](../../internal/resolver/array_test.go) cover partial selections, mixed truth values and masks that can clear a word.

| ID | Observation | Expected behavior | Representative cases |
|---|---|---|---|
| B26 | Merging writes across candidates erased their separate nonzero proofs. | Apply writes to each candidate before merging. | `partialCandidate`, `partialCandidateCanClear` |
| B27 | A runtime column included values outside a preceding slice. | Compose the candidate interval with each enclosing slice, including reversed strides. | `boundedColumn`, `nestedRuntimeOutside` |
| B28 | A full slice lost the nonzero property of a vector. | Preserve it only if every source bit is selected. | `wholeVector`, `partialVector` |
| B29 | Reading scalar bit cells separately lost the truth of each row. | Combine complete candidate rows before merging. | `nonzeroRow`, `middleAxis`, `mixedRow` |
| B30 | Angle and float choices lost a shared truth value. | Check the same truth before and after converting an array. | `angleChoices`, `floatChoices`, `zeroFloats` |
| B31 | Identity operations lost nonzero information. | Preserve it through safe masks, zero shifts and negation, and resolve integer zero comparisons. | `nonzeroExpressions`, `maskedCandidate` |
| B32 | Ordering a scalar bit against a one-bit register or word subscript produced a type error. | Promote the scalar to a one-bit register in either operand position, as for bitwise operations. | `mixedBitComparison`, `compareBitWithSingleBitRegister`, `compareWordSubscriptWithBit` |

### B33 — Read-only measurement destinations in structured IR (fixed)

A producer can mark the first declaration of `bit b=0; qubit q; b=measure q;` as constant, or mark a measured register as an input. The compiler rejects such source writes. Direct IR bypassed that check and the resolver drew the measurement while execution rejected it. Ordinary assignments and measurements now share a writable-binding check. `TestExecute_readOnlyMeasurement` covers both consumers.

### B34 — Early exit from an array loop (fixed)

With an expansion limit of one, `qubit q; array[int,3] a={0,1,2}; for int i in a { reset q; break; }` should resolve one reset. The SVG renderer omits this initial reset. The resolver rejected the array length before entering the loop. It now checks the iteration budget when entering each iteration. `TestWithMaxExpansion` covers both early exit and exhaustion, and `TestCLI` checks the flag.

### B35–B39 — Static resolution and diagram labels (fixed)

| ID | Failure | Regression coverage |
| --- | --- | --- |
| B35 | Replacing a sized integer with a bare number changed modular arithmetic and made word indexing invalid. | `TestSVG_rotationParameters` extracts XML labels, recompiles them and checks deterministic states for `fixedWidthSum` and `wordIndex`. |
| B36 | A call containing `end` left later operations in the diagram. | `TestNewLayout_staticControlFlow` checks direct, nested and loop exits, early returns and short-circuiting. `conditionalEnd` checks rejection when termination is uncertain. |
| B37 | Unknown scalar bits failed ordering comparisons against one-bit vectors. | `measuredBitComparison` and `measuredBitComparisonOne` cover both operand orders and measurement outcomes. |
| B38 | Reading a partially measured bit array as a number lost its known iteration count. | `measuredBitLoop`, `partialRegisterLoop` and `measuredLoopIndex` distinguish known length from unknown wire selection. |
| B39 | Loop-local identifiers survived expansion with no binding in the diagram. | `TestSVG_rotationParameters` replays each iteration separately for integers, bits, vectors and angles. |

`TestCLI` exercises the array reshape limit. `TestWithMaxExpansion` checks the inclusive cell bound and counts a terminal subroutine box against the operation limit. The static control-flow table also checks nested pure calls and readonly array lookups.

### B40–B47 — Function effects and expression provenance (fixed)

| ID | Failure | Regression coverage |
| --- | --- | --- |
| B40 | An opaque caller missed `end` in nested parameter sizes. | `endInNestedQubitSize` and `endInNestedArraySize` check the last visible operation and the executor state. |
| B41 | A cast dimension could terminate the program inside a subroutine. | `endInCastDimension` checks that no later gate appears. |
| B42 | A pure function rejected a measured left operand of a logical operator even with fixed wiring. | `pureUnknownAnd` and `pureUnknownOr` exercise both deterministic input states. |
| B43 | Static conditions in opaque functions produced ambiguous termination. | `constantFalseEnd`, `constantTrueEnd`, `constantSwitchEnd` and `boundedLoopEnd` cover path selection. |
| B44 | A rotation referenced stale array contents after a write. | `updatedArray`, `updatedArrayWord` and `updatedReadonlyArgument` replay the extracted rotation labels. |
| B45 | A measured loop item had no visible source. | `measuredLoopSource` and `measuredLoopLocal` check source indices and known elements. |
| B46 | Local measurement wires shared an ambiguous name. | `repeatedMeasurementWire`, `measuredWordWires` and `constantWire` check labels and references. |
| B47 | Errors printed internal Go types instead of expressions. | `unknownWireExpression` and `scalarIndex` check the source expression in diagnostics. |

`TestWithMaxExpansion` and `TestCLI` check the independent call budget using a pure function with two nested calls. The three calls fit a budget of three and exceed a budget of two.

The follow-up cases `singleSubscriptEvaluation` and `skippedCastEnd` guard evaluation order. `skippedLoopOperand` checks that a short-circuited operand does not leave an unbound name in the label. `measuredSetPrecedence` checks parentheses when substituting a dynamic set element into a rotation.

### B48–B52 — Compiler and executor validation (fixed)

| ID | Failure | Regression coverage |
|---|---|---|
| B48 | Go string unquoting changed include paths and rejected single quotes. | `TestConformance` exercises a single-quoted include. `TestWithFileIncludes_disabled` checks the literal backslash. |
| B49 | A void call used as a value could commit side effects by executing `end`. | `voidCallWithEnd` checks execution, SVG resolution and session rollback. |
| B50 | Empty slices lost their inner dimensions during explicit casts. | `emptySliceCastShape`, `emptySliceCastRank` and `emptyArrayBitCasts` check shape and bit packing. |
| B51 | Resolved gate bodies silently skipped symbolic barrier and nop operands. | `TestValidate_invalid` rejects both forms in hand-built IR. |
| B52 | Empty broadcasts skipped gate lookup and signature checks. | `TestExecute_invalidCircuit` covers unknown, primitive and user-defined gates. |

Two scope and alias rules are now explicit. Input and output declarations require global scope (`TestConformance`). A quantum alias cannot contain the same wire twice, including through an index set (`duplicateAliasIndices`). A standalone nop still permits repeated wires.

### B53–B57 — Return expressions, array inputs and scope (fixed)

| ID | Failure | Regression coverage |
|---|---|---|
| B53 | A void function could return an expression that reached `end` and committed state. | `voidReturnWithEnd` checks static rejection and session rollback. |
| B54 | Empty arrays skipped width checks when packing or casting bit vectors. | `TestExecute_staticErrors` checks both consumers with empty rows and registers. |
| B55 | A nil input cell or row silently initialized to zero. | `TestWithInputs_invalid` covers cells, nested cells and rows. |
| B56 | Hand-built IR could declare global-only names inside a block. | `TestValidate_invalid` covers input, output, arrays, qubits, gates and functions. |
| B57 | A function could access a resolved outer wire by number. | `functionCapturesResolvedQubit` checks that functions must use their parameters. |

`TestNewLayout_measurementOrder` checks that bitwise compound measurements use the same source and destination wires as plain measurements. The executor checks the resulting bits. Static resolution preserves zeros under AND and ones under OR. `TestNewLayout_bitViews` covers compound measurements on scalars, registers, slices, words and array rows. `TestResolve_invalid` checks branches that still depend on the measurement.

### B58 — Mutable array arguments bound to temporary casts (fixed)

A write through `f(array[int,2](a))` changed only a temporary copy. Both execution and SVG resolution now check the base expression before evaluating the argument. `TestExecute_staticErrors` covers direct casts, sliced casts and bit arrays. `TestConformance` checks write-through on a named slice and reading a readonly cast.

### B59–B61 — Invalid declarations and mutable arguments (fixed)

| ID | Failure | Regression coverage |
|---|---|---|
| B59 | Qubit allocation silently ignored initializers and input flags. | `TestExecute_invalidDeclarations` checks hand-built IR in the executor and SVG. |
| B60 | An input could override the initializer of a compile-time constant. | `constantInputOverride` supplies 5 for a constant initialized to 1. |
| B61 | An earlier argument could execute `end` before a mutable cast was rejected. | `TestExecute_staticErrors` checks skipped branches, uncalled functions, short circuits, cast dimensions, readonly forwarding and early termination. |

### B62–B64 — Mutable array references in static checks (fixed)

| ID | Failure | Regression coverage |
|---|---|---|
| B62 | Input arrays and bit registers lost their readonly status before execution and between session fragments. | `TestWithInputs_invalid`, `TestSession_Execute_readonlyInputs` and `TestExecute_staticErrors` cover skipped branches, slices and an earlier argument that executes `end`. |
| B63 | A scalar variable or fully indexed cell passed the mutable reference check. | `mutableScalarName`, `mutableScalarCell`, `mutableScalarBit` and `mutableSlicedCell` exercise scalar selections. |
| B64 | Slicing a numeric word produced a temporary register accepted as a mutable reference. | `mutableWordSlice` and `mutableWordRowSlice` check detached slices. `TestConformance` verifies writes through bit register slices, register elements and array rows. |

### B65–B66 — Mutable argument subscripts (fixed)

| ID | Failure | Regression coverage |
|---|---|---|
| B65 | Set selection on an array passed static checks even though only registers support it. | `mutableArraySet`, `mutableArraySetAfterRange` and `mutableSetAfterEnd` cover skipped code and early termination. |
| B66 | Multiple ranges in a single bracket exceeded the current rank. | `mutableExtraArrayAxis`, `mutableExtraRegisterAxis`, `mutableExtraAxisAfterRow` and `mutableExtraAxisAfterEnd` check each bracket against the remaining axes. |

`TestConformance` checks write-through on chained slices and register sets, including a bit register selected from an array.

## Run history

### Initial iteration from de31a2b

The working tree with the initial fix passed `make qa` on Go 1.27.4, darwin/arm64. Thirteen of the 14 packages listed by Go had their own tests. Callers exercised `gen/parser` indirectly. ANTLR emits a `goto` after a `return` to prevent unused labels, so vet disables only the unreachable-code check for that package. Generated files were unchanged.

| Check | Result |
|---|---|
| TestConformance, TestShortCircuitWidth, TestBuiltinShadow | Versions, rejection stages, constant widths, shadowing, reverse loops, arrays, broadcast gates, inversion, and measurement passed. |
| TestFixtureRoundTrip | Formatting, IR cloning, and recompilation agreed for 29 positive fixtures. Two negative fixtures failed at the expected stages. |
| TestRegisterProperties | The independent Go integer model matched direct execution and sessions for 640 combinations of 10 widths and 8 × 8 operations on the first and last bits. |
| TestCLI | Standard input, files, lexing, parsing, formatting, validation, limits, Bell output, and XML parsing for 17 SVG examples in two themes passed. |
| FuzzProgram | 3,001 executions passed for widths 1–64 and up to 12 statements using assignment, shifts, inversion, conditionals, XOR, and range copying. |
| FuzzPow | 3,000 executions passed for products of positive and negative matrix powers. |

### Shared implementation from bd39c1c

| Fixed behavior | Regression |
|---|---|
| SVG used stale values when an array and its bit row were passed separately during parameter-size evaluation. | `TestResolve_array` and `TestResolve_invalidArray` in `internal/resolver` cover writes in both directions. |
| Arithmetic after a power with unknown exponent sign lost the integer result width. | `TestExecute_staticErrors` in `tools/qa` covers addition, multiplication, division, and bitwise AND. |
| Copying a partially measured value into a register or converting it to an integer lost known bits. | `TestResolve_array` and `TestResolve_invalidArray` in `internal/resolver` also check measurement after copying. |
| SVG missed invalid widths and switch types in uncalled functions. | `TestExecute_staticErrors` checks both the executor and SVG. |
| SVG accepted missing arguments for CU, cU, and CRX in resolved IR. | `TestNewLayout_gateParameterCount` in `svg`. |

On macOS, `make qa`, `go test -count=1 ./tools/qa`, and `go test -race ./...` passed. FuzzProgram and FuzzPow each ran 3,000 times. Both golangci-lint 2.12.2 and 2.15.0 reported zero issues. Linux CI was outside this run. SVG does not predict the effects of subroutine bodies and reports an error when a wire cannot be determined statically.

### Follow-up from fc44bd9

All six follow-up findings (B2–B7) have fixed regressions. The final macOS run passed `make qa`, `go test -count=1 ./tools/qa`, and `go test -race -count=1 ./...`. The final QA run used `GOFLAGS=-buildvcs=false` to avoid a read-only module cache warning. Go listed 18 packages, with 15 tested directly. Callers exercised the generated parser and both internal packages. FuzzProgram ran 3,008 times and FuzzPow ran 3,000 times. Both golangci-lint 2.12.2 and 2.15.0 reported zero issues.

A separate local comparison replayed 13,218 generated inputs from the review. Acceptance changed for two shift expressions, 114 invalid switch expressions, and three valid switch expressions. No replay panicked. These counts describe the local sample. The permanent suite keeps representative regressions with independent expected outcomes, including the executor's final state and the SVG operation wires.

### Follow-up from e8a0258

The local macOS run passed `make qa`, `go test -count=1 ./tools/qa` and `go test -race -count=1 ./...`. FuzzProgram and FuzzPow each ran 3,000 times. Both golangci-lint 2.12.2 and 2.15.0 reported zero issues.

A separate replay covered 13,251 programs, 15,552 type conversions and 432 casts that passed the entire source register to a mutable parameter. No replay panicked. The type conversion results stayed unchanged. Before the fix, 112 of the 432 casts produced an incorrect wire. SVG now rejects all 432 because any bit of the register may change. The disjoint slice regression checks that a write confined to a different bit still allows rendering.

### Follow-up from f2ded01

On macOS, `make qa`, `go test -count=1 ./tools/qa` and `go test -race -count=1 ./...` passed. FuzzProgram ran 3,048 times and FuzzPow ran 3,000 times. Both golangci-lint 2.12.2 and 2.15.0 reported zero issues.

The local replay included 1,044 subscript programs that passed the entire indexed storage to a mutable parameter. Before the fix SVG drew 252 incorrect targets. It now rejects all 1,044 because the selected bit may have changed. The permanent disjoint-slice case still renders. A separate 29,235 executions of earlier programs, type conversions and casts matched the previous results.

The partial-bit replay used 5,966 programs with each of two deterministic measurement outcomes. For each outcome 4,387 layouts matched the executor's target and 1,579 were rejected. No accepted layout had a target mismatch. These counts apply to the local sample only.

### Follow-up from de51661

The macOS run passed `make qa`, `go test -count=1 ./tools/qa` and `go test -race -count=1 ./...`. Both fuzz targets ran 3,000 times. Both golangci-lint 2.12.2 and 2.15.0 reported zero issues.

A local replay included the 144 array casts, 1,044 side-effecting subscripts, 850 nested measurement selections, 7,000 combinations of bit operations and 3,200 mixed-width integer programs with each of two deterministic measurement outcomes. Of 15,438 executions, 10,139 layouts matched the executor's target and 5,299 were rejected. All 144 casts now report a static-number error. These counts describe the sample only.

## Replaying failures

Go's execution counts include seeds and may slightly exceed the requested budget with parallel workers. They do not measure distinct inputs or guarantee path coverage. CI runs on pull requests targeting main, pushes to main, and manual triggers. Restore a minimized input from the job log to the same corpus path and replay it with a command such as `go test ./tools/qa -run='FuzzProgram/HASH'`. Add a fixed regression for each cause before starting the next iteration.

## Remaining coverage and priorities

1. The checklist covers representative cases only. A separate initial `go test -cover ./...` run measured package-local statement coverage of 25.1% for the root, 52.5% for constant, 56.1% for ir, and 77.8% for value. These figures exclude execution through other packages and subprocesses. Prioritize CLI read errors, nested types, and invalid hand-built IR.
2. The generator implements a subset of the grammar. Remaining areas include malformed syntax, deep recursion, very large inputs, measurement statistics, visual overlap in SVG, and interoperability with other implementations. Consumers that share code can agree on an incorrect result. Use independent expected states and wire IDs when possible.
3. The initial run did not exercise the race detector, Linux CI, or other architectures. Later macOS runs include race detection. Linux CI and other architectures remain outside the local audit. Add positive and negative tests for U1–U2 once their contracts are settled.
