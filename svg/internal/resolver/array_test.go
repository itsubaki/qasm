package resolver_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/svg/internal/resolver"
)

func TestResolve_array(t *testing.T) {
	cases := []struct {
		name   string
		decl   string
		call   string
		qubits [][]ir.Qubit
	}{
		{
			name:   "partialOrMeasurement",
			decl:   `qubit[3] q; bit v=measure q[0]; array[bit,2,3] a={"001","110"}; array[bit[3],1] b={a[int(v)]};`,
			call:   `b[0][2] |= measure q[1]; x q[int(bool(b[0]))];`,
			qubits: [][]ir.Qubit{{0}, {1}, {1}},
		},
		{
			name:   "reversedCandidateWrite",
			decl:   `qubit[3] q; bit v=measure q[0]; array[bit,2,3] a={"001","110"}; array[bit,1,3] b={a[int(v)]};`,
			call:   `b[0,0]=measure q[1]; array[bit,3] c=b[0,2:-1:0]; x q[int(bool(c[0:1]))];`,
			qubits: [][]ir.Qubit{{0}, {1}, {1}},
		},
		{
			name:   "multipleOnesPerCandidate",
			decl:   `qubit[3] q; bit v=measure q[0]; array[bit,2,3] a={"001","110"}; bit[3] b=a[int(v)];`,
			call:   `x q[int(bool(b << 1))]; x q[int(bool(uint[2](uint[3](b))))]; b[0]=0; x q[int(bool(b))];`,
			qubits: [][]ir.Qubit{{0}, {1}, {1}, {1}},
		},
		{
			name:   "arrayCompoundMeasurement",
			decl:   `qubit[3] q; array[bit,3] b="100";`,
			call:   `b |= measure q; x q[int(b[0])]; b[1]=0; b[1] &= measure q[1]; x q[int(b[1])];`,
			qubits: [][]ir.Qubit{{0}, {1}, {2}, {1}, {1}, {0}},
		},
		{
			name:   "registerOrMeasurement",
			decl:   `qubit[3] q; bit v=measure q[0]; array[bit,2,3] a={"010","001"}; bit[3] b=a[int(v)];`,
			call:   `b |= measure q; x q[int(bool(b[1:2]))];`,
			qubits: [][]ir.Qubit{{0}, {0}, {1}, {2}, {1}},
		},
		{
			name:   "rowOrMeasurement",
			decl:   `qubit[3] q; bit v=measure q[0]; array[bit,2,3] a={"010","001"}; array[bit,1,3] b={a[int(v)]};`,
			call:   `b[0] |= measure q; x q[int(bool(b[0]))];`,
			qubits: [][]ir.Qubit{{0}, {0}, {1}, {2}, {1}},
		},
		{
			name:   "writeOutsideNonzeroBits",
			decl:   `qubit[3] q; bit v=measure q[0]; array[bit,2,3] a={"010","001"}; bit[3] b=a[int(v)];`,
			call:   `b[0]=measure q[1]; x q[int(bool(b))]; b[0]=0; x q[int(bool(b))];`,
			qubits: [][]ir.Qubit{{0}, {1}, {1}, {1}},
		},
		{
			name:   "rowWriteOutsideNonzeroBits",
			decl:   `qubit[3] q; bit v=measure q[0]; array[bit,2,3] a={"010","001"}; array[bit,1,3] b={a[int(v)]};`,
			call:   `b[0,0]=measure q[1]; x q[int(bool(b[0]))]; b[0,0]=0; x q[int(bool(b[0]))];`,
			qubits: [][]ir.Qubit{{0}, {1}, {1}, {1}},
		},
		{
			name:   "sliceNonzeroBits",
			decl:   `qubit[3] q; bit v=measure q[0]; array[bit,2,3] a={"010","001"}; array[bit,3] b=a[int(v)];`,
			call:   `x q[int(bool(b[2:-1:1]))]; x q[int(bool(a[int(v),1:2]))];`,
			qubits: [][]ir.Qubit{{0}, {1}, {1}},
		},
		{
			name:   "shiftNonzeroBits",
			decl:   `qubit[3] q; bit v=measure q[0]; array[bit,2,3] a={"010","001"}; bit[3] b=a[int(v)];`,
			call:   `x q[int(bool(b << 1))]; x q[int(bool(uint[2](uint[3](b))))];`,
			qubits: [][]ir.Qubit{{0}, {1}, {1}},
		},
		{
			name:   "disjointMeasuredRow",
			decl:   `qubit[2] q; bit v=measure q[0]; array[bit,2,2] a={{1,0},{0,1}};array[bit,2,2] c={a[int(v)],"00"};`,
			call:   `c[1,0]=measure q[1]; array[bit,2] b=c[0]; x q[int(bool(c[0]))]; x q[int(bool(b))];`,
			qubits: [][]ir.Qubit{{0}, {1}, {1}, {1}},
		},
		{
			name:   "unpackedNonzeroRow",
			decl:   `qubit[2] q; bit v=measure q[0]; array[bit,2,2] a={{1,0},{0,1}};array[bit,2,2] c={a[int(v)],"00"};`,
			call:   `array[bit[2],2] d=array[bit[2],2](c); array[bit,2,2] e=array[bit,2,2](d); x q[int(bool(e[0]))]; x q[int(bool(e[1]))];`,
			qubits: [][]ir.Qubit{{0}, {1}, {0}},
		},
		{
			name:   "snapshotCandidateRows",
			decl:   `qubit[2] q; bit v=measure q[0]; array[bit,2,2] a={{1,0},{0,1}};array[bit,2,2] c={a[int(v)],"00"};`,
			call:   `array[bit,2,2,2] d={c,c}; array[bit,2,2] e=d[int(v)]; x q[int(bool(e[0]))]; x q[int(bool(e[1]))];`,
			qubits: [][]ir.Qubit{{0}, {1}, {0}},
		},
		{
			name:   "nonzeroRowInMatrix",
			decl:   `qubit[2] q; bit v=measure q[0]; array[bit,2,2] a={{1,0},{0,1}};`,
			call:   `array[bit,2,2] c={a[int(v)],"00"}; x q[int(bool(c[0]))]; x q[int(bool(c[1]))];`,
			qubits: [][]ir.Qubit{{0}, {1}, {0}},
		},
		{
			name:   "nonzeroRowCopyAfterWrite",
			decl:   `qubit[2] q; bit v=measure q[0]; array[bit,2,2] a={{1,0},{0,1}};`,
			call:   `array[bit,1,2] c={a[int(v)]}; array[bit,1,2] d=c; c[0,0]=0; x q[int(bool(d[0]))];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "copyMeasuredRow",
			decl:   `qubit[2] q; bit[2] v=measure q; array[bit,2,2] a={v,"01"};`,
			call:   `array[bit,2,2] b=a; x q[int(b[1,1])];`,
			qubits: [][]ir.Qubit{{0}, {1}, {1}},
		},
		{
			name:   "reverseMeasuredRowsAndColumns",
			decl:   `qubit[2] q; bit[2] v=measure q; array[bit,2,2] a={v,"01"};`,
			call:   `array[bit,2,2] b=a[1:-1:0,1:-1:0]; x q[int(b[0,0])]; x q[int(b[0,1])];`,
			qubits: [][]ir.Qubit{{0}, {1}, {1}, {0}},
		},
		{
			name:   "registerRow",
			decl:   `qubit[2] q; bit[2] v="10"; array[bit,1,2] a={v};`,
			call:   `v="01"; x q[int(a[0,0])]; x q[int(a[0,1])];`,
			qubits: [][]ir.Qubit{{1}, {0}},
		},
		{
			name:   "nestedRegisterRows",
			decl:   `qubit[2] q; bit[3] v="101"; array[bit,1,2,2] a={{"01",v[0:1]}};`,
			call:   `x q[int(a[0,0,0])]; x q[int(a[0,1,0])];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "runtimeRow",
			decl:   `qubit[2] q; bit b; array[uint[2],2,2] a={{0,1},{2,3}};`,
			call:   `b=measure q[0]; x q[int(a[int(b)][:][1]&1)];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "allNonzero",
			decl:   `qubit[2] q; bit b; array[uint[2],2] a={1,2};`,
			call:   `b=measure q[0]; x q[int(bool(a[int(b)]))];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "nonzeroArrayCell",
			decl:   `qubit[2] q; array[uint[2],1] a={1};`,
			call:   `a[0][0]=measure q[0]; x q[int(array[bool,1](a)[0])];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "bitArrayZeroExtension",
			decl:   `qubit[2] q; array[bit[2],1] a={"11"};`,
			call:   `a[0]=measure q; x q[int(array[uint[2],1](a)[0]>>2)];`,
			qubits: [][]ir.Qubit{{0}, {1}, {0}},
		},
		{
			name:   "sizedArrayRoundTrip",
			decl:   `qubit[2] q; array[uint[2],1] a={1};`,
			call:   `a[0][0]=measure q[0]; x q[int(array[bit[2],1](array[uint[2],1](a))[0][1])];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "commonColumnBit",
			decl:   `qubit[2] q; bit b; array[uint[2],2,2] a={{0,1},{2,3}};`,
			call:   `b=measure q[0]; x q[uint[1](a[int(b),1][1])];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "nonzeroBitVector",
			decl:   `qubit[2] q; bit[2] a="01";`,
			call:   `a[0]=measure q[0]; x q[int(bool(a))];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "unmeasuredColumnAfterReverse",
			decl:   `qubit[2] q; array[bit,2,3] a={{0,0,0},{1,0,1}};`,
			call:   `a[1:-1:0,2:-1:0][0,0:1]=measure q; x q[int(a[1,0])];`,
			qubits: [][]ir.Qubit{{0}, {1}, {1}},
		},
		{
			name:   "unmeasuredBitAfterReverse",
			decl:   `qubit[2] q; array[bit[2],2] a={"01","10"};`,
			call:   `a[1:-1:0][0][1:-1:0][0]=measure q[0]; x q[int(a[1][0])];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "maskedRow",
			decl:   `qubit[2] q; array[bit[2],1] a={"01"};`,
			call:   `a[0][0]=measure q[0]; x q[uint[2]("01" & a[0])];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "knownBitAfterRegisterCopy",
			decl:   `qubit[2] q; array[bit[2],1] a={"01"};`,
			call:   `a[0][0]=measure q[0]; bit[2] b=a[0]; x q[int(b[1])];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "knownBitAfterWordCast",
			decl:   `qubit[2] q; array[bit[2],1] a={"01"};`,
			call:   `a[0][0]=measure q[0]; uint[2] b=uint[2](a[0]); x q[uint[1](b[1])];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name: "aliasedArgumentAfterMutation",
			decl: `def setbit(mutable array[bit[2],1] a,qubit c)->int{a[0]="01";return 1;}
				def g(mutable array[bit[2],1] a,readonly array[bit,2] b,qubit c,qubit[1] t,qubit[2] u){}
				qubit[4] q; array[bit[2],1] a;`,
			call:   `setbit(a,q[0]); g(a,a[0],q[0],q[1:1],q[2:3]);`,
			qubits: [][]ir.Qubit{{0}, {0, 1, 2, 3}},
		},
		{
			name:   "unmeasuredBit",
			decl:   `qubit[2] q; array[bit[2],2] v={"01","10"};`,
			call:   `v[0][0]=measure q[0]; x q[int(v[0][1])];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "unmeasuredWordBit",
			decl:   `qubit[2] q; array[uint[2],2] v={1,0};`,
			call:   `v[0][0]=measure q[0]; x q[uint[1](v[0][-1])];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "unmodifiedBit",
			decl:   `def f(mutable array[bit,1] a,qubit c){a[0]=true;} qubit[2] q; array[bit[2],2] v={"01","10"};`,
			call:   `f(v[0][0:0],q[0]); x q[int(v[0][1])];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "chainedBitSlice",
			decl:   `qubit[2] q; array[bit[3],2] v={"010","101"};`,
			call:   `v[0][2:-1:0][0]=measure q[0]; x q[int(v[0][0:1][1])];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "unpackedUnmeasuredBit",
			decl:   `qubit[2] q; array[bit[2],2] v={"01","10"};`,
			call:   `v[0][0]=measure q[0]; array[bit,2,2] b=array[bit,2,2](v); x q[int(b[0,1])];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "copiedBitRow",
			decl:   `qubit[2] q; array[bit[2],2] v={"01","10"};`,
			call:   `v[0][0]=measure q[0]; array[bit[2],2] b=v; v[0][1]=measure q[0]; x q[int(b[0][1])];`,
			qubits: [][]ir.Qubit{{0}, {0}, {1}},
		},
		{
			name: "bitSliceAfterDisjointArgumentWrite",
			decl: `def f(mutable array[bit,1] a,qubit c)->int{a[0]=true;return 0;}
				def g(readonly array[bit,1] b,int k,qubit[2] t){} qubit[2] q; array[bit[2],1] v={"01"};`,
			call:   `g(v[0][1:1],f(v[0][0:0],q[0]),q);`,
			qubits: [][]ir.Qubit{{0}, {0, 1}},
		},
		{
			name:   "castWordSlice",
			decl:   `qubit[2] q; array[uint[2],2] a={1,0};`,
			call:   `array[bit,2] b=array[bit,2](a[0][:]); x q[uint[2](b)];`,
			qubits: [][]ir.Qubit{{1}},
		},
		{
			name: "bitRowMutatedByLaterArgument",
			decl: `def f(mutable array[bit[2],2] a,qubit c)->int{a[0]="01";return 0;}
				def g(readonly array[bit,2] v,int z,qubit[2] q){} qubit[2] q; array[bit[2],2] a;`,
			call:   `g(a[0][:],f(a,q[0]),q);`,
			qubits: [][]ir.Qubit{{0}, {0, 1}},
		},
		{
			name:   "sliceUnchangedCellAfterWrite",
			decl:   `def f(mutable array[int,1] a,qubit c)->int{a[0]=1;return 2;} qubit[2] q; array[int,2] a={1,0};`,
			call:   `f(a[1:1],q[1]); array[int,2] b=array[int,2](a[:]); x q[b[0]];`,
			qubits: [][]ir.Qubit{{1}, {1}},
		},
		{
			name: "sliceMutatedByLaterArgument",
			decl: `def f(mutable array[int,2] a,qubit c)->int{a[0]=1;return 0;}
				def g(readonly array[int,2] v,int z,qubit[2] q){} qubit[2] q; array[int,2] a;`,
			call:   `g(a[:],f(a,q[0]),q);`,
			qubits: [][]ir.Qubit{{0}, {0, 1}},
		},
		{
			name: "signatureMutableForward",
			decl: `def f(mutable array[int,2] a,qubit c)->int{a[0]=1;return 2;}
				def g(mutable array[int,2] a,qubit c,int n,qubit[2] b){} array[int,2] v; qubit[3] q;`,
			call:   `g(v,q[0],f(v,q[0]),q[1:2]);`,
			qubits: [][]ir.Qubit{{0}, {0, 1, 2}},
		},
		{
			name: "signatureBitCopy",
			decl: `def f(mutable array[bit,2] a,qubit c)->int{a[0]=true;return 2;}
				def g(bit[2] a,qubit c,int n,qubit[2] b){} bit[2] v; qubit[3] q;`,
			call:   `g(v,q[0],f(v,q[0]),q[1:2]);`,
			qubits: [][]ir.Qubit{{0}, {0, 1, 2}},
		},
		{
			name:   "emptyMutableSlice",
			decl:   `def f(mutable array[int,#dim=1] a,mutable array[int,#dim=1] b,qubit c){} qubit q; array[int,2] a;`,
			call:   `f(a,a[1:0],q); f(a[1:0],a,q);`,
			qubits: [][]ir.Qubit{{0}, {0}},
		},
		{
			name:   "constantRowLength",
			decl:   `const uint n=2; qubit q; array[int,n] a={0,0};`,
			call:   `array[int,1,2] b={a};`,
			qubits: nil,
		},
		{
			name:   "constantRowZero",
			decl:   `const uint n=2; qubit[2] q; array[int,n] a={0,0};`,
			call:   `array[int,1,2] b={a}; x q[b[0,0]];`,
			qubits: [][]ir.Qubit{{0}},
		},
		{
			name:   "rowBeforeMutableInitializer",
			decl:   `def f(mutable array[int,2] a,qubit c)->int{a[0]=1;return 0;} qubit[2] q; array[int,2] v={0,1};`,
			call:   `array[int,2,2] b={v,{f(v,q[0]),0}}; x q[b[0,1]];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "rowBeforeMutableSlice",
			decl:   `def f(mutable array[int,1] a,qubit c)->int{a[0]=1;return 0;} qubit[2] q; array[int,2] v={0,1};`,
			call:   `array[int,2,2] b={v,{f(v[0:0],q[1]),0}}; x q[b[0,0]];`,
			qubits: [][]ir.Qubit{{1}, {0}},
		},
		{
			name:   "unpackAfterMeasurement",
			decl:   `qubit[2] q; array[bit[2],2] a={"01","10"};`,
			call:   `a[0]=measure q; array[bit,2,2] b=array[bit,2,2](a); x q[int(b[1,0])];`,
			qubits: [][]ir.Qubit{{0}, {1}, {1}},
		},
		{
			name:   "packAfterMeasurement",
			decl:   `qubit[2] q; array[bit,2,2] a={{false,true},{false,false}};`,
			call:   `a[1,0]=measure q[0]; array[bit[2],2] b=array[bit[2],2](a); x q[uint[2](b[0])];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "nestedUntouchedCell",
			decl:   `qubit[2] q; array[bit,2] v={false,true};`,
			call:   `v[0]=measure q[0]; array[bit,1,2] b={v}; x q[int(b[0,1])];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "nestedZeroRow",
			decl:   `qubit[2] q; array[int,2] a={0,0};`,
			call:   `array[int,1,2] b={a}; x q[b[0,0]];`,
			qubits: [][]ir.Qubit{{0}},
		},
		{
			name:   "packBitRows",
			decl:   `qubit[2] q; array[bit,2,2] a={{false,true},{false,false}};`,
			call:   `array[bit[2],2] b=array[bit[2],2](a); x q[uint[2](b[0])];`,
			qubits: [][]ir.Qubit{{1}},
		},
		{
			name:   "unpackBitRegisters",
			decl:   `qubit[2] q; array[bit[2],2] a={"01","10"};`,
			call:   `array[bit,2,2] b=array[bit,2,2](a); x q[int(b[0,1])];`,
			qubits: [][]ir.Qubit{{1}},
		},
		{
			name:   "constantBitArraySize",
			decl:   `qubit[uint[2](array[bit,2]("01"))] q;`,
			call:   `x q;`,
			qubits: [][]ir.Qubit{{0}},
		},
		{
			name:   "constantBitArrayControl",
			decl:   `qubit[2] q;`,
			call:   `ctrl(uint[2](array[bit,2]("01"))) @ x q[0],q[1];`,
			qubits: [][]ir.Qubit{{0, 1}},
		},
		{
			name:   "measurementPreservesOtherElement",
			decl:   `qubit[2] q; array[bit[2],2] a={"01","00"};`,
			call:   `a[1]=measure q; x q[uint[2](a[0])];`,
			qubits: [][]ir.Qubit{{0}, {1}, {1}},
		},
		{
			name:   "measurementPreservesOtherColumn",
			decl:   `qubit[2] q; array[bit,2,2] a={"00","00"};`,
			call:   `a[0:1,1]=measure q; x q[int(a[0][0])];`,
			qubits: [][]ir.Qubit{{0}, {1}, {0}},
		},
		{
			name:   "mutableSlicePreservesOtherElement",
			decl:   `def f(mutable array[int,1] a,qubit b){a[0]=0;} array[int,2] v={0,1}; qubit[2] q;`,
			call:   `f(v[0:0],q[0]); x q[v[1]];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "mutableStridedView",
			decl:   `def f(mutable array[int,2] a,qubit b){} array[int,4] v={0,1,0,1}; qubit[2] q;`,
			call:   `f(v[0:2:2],q[0]); x q[v[1:3][0]];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "explicitArrayCast",
			decl:   `array[int,2] a={1,0}; qubit[2] q;`,
			call:   `array[float,2] b=array[float,2](a); x q[int(b[0])];`,
			qubits: [][]ir.Qubit{{1}},
		},
		{
			name:   "readonlyCastTemporary",
			decl:   `def f(readonly array[int,2] a,qubit b){} array[int,2] v={1,0}; qubit[2] q;`,
			call:   `f(array[int,2](v),q[0]); x q[v[0]];`,
			qubits: [][]ir.Qubit{{0}, {1}},
		},
		{
			name:   "defaultAngleMeasurement",
			decl:   `qubit q; angle a; angle b=0; array[angle,2] v;`,
			call:   `a[0]=measure q; b[0]=measure q; v[1][0]=measure q;`,
			qubits: [][]ir.Qubit{{0}, {0}, {0}},
		},
		{
			name:   "disjointMutableSlices",
			decl:   `def f(mutable array[int,2] a,mutable array[int,2] b,qubit c){} qubit q; array[int,4] v;`,
			call:   `f(v[0:2:2],v[1:2:3],q);`,
			qubits: [][]ir.Qubit{{0}},
		},
		{
			name:   "disjointColumns",
			decl:   `def f(mutable array[int,2] a,mutable array[int,2] b,qubit c){} qubit q; array[int,2,2] v;`,
			call:   `f(v[0:1,0],v[0:1,1],q);`,
			qubits: [][]ir.Qubit{{0}},
		},
		{
			name:   "disjointRegisterSlices",
			decl:   `def f(mutable array[bit,2] a,mutable array[bit,2] b,qubit c){} qubit q; bit[4] v;`,
			call:   `f(v[0:2][0:1],v[{2,3}],q);`,
			qubits: [][]ir.Qubit{{0}},
		},
		{
			name: "constantArrayParameterLength",
			decl: `const uint n=2;
                def f(qubit b, readonly array[int[2],n] a) {}
                qubit[2] q; array[int[2],2] a;`,
			call:   `f(q[1],a);`,
			qubits: [][]ir.Qubit{{1}},
		},
		{
			name: "bitArrayMeasurement",
			decl: `qubit[2] q; array[bit,2] dst;`,
			call: `array[bit,2] a = measure q; dst = measure q;`,
			qubits: [][]ir.Qubit{
				{0},
				{1},
				{0},
				{1},
			},
		},
		{
			name: "bitArrayAndRegisterParameters",
			decl: `
				def readBits(bit[2] a, qubit b) {}
				def change(mutable array[bit,2] a, qubit b) {}
				qubit q;
				bit[2] bits;
				array[bit,2] a = bits;
			`,
			call: `bit[2] copy = a; readBits(a,q); change(bits,q);`,
			qubits: [][]ir.Qubit{
				{0},
				{0},
			},
		},
		{
			name: "functionInitializer",
			decl: `def f(qubit a) -> int { U(pi,0,pi) a; return 1; } qubit[2] q;`,
			call: `array[int,2] a={f(q[0]),1}; x q[a[1]];`,
			qubits: [][]ir.Qubit{
				{0},
				{1},
			},
		},
		{
			name: "matchingArraySlice",
			decl: `def f(readonly array[int[2],2] a, qubit b) {} array[int[2],3] a; qubit q;`,
			call: `f(a[0:1],q);`,
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "arrayIndex",
			decl: `array[int,2] a={0,1}; qubit[2] q;`,
			call: `x q[a[1]];`,
			qubits: [][]ir.Qubit{
				{1},
			},
		},
		{
			name: "negativeArrayIndex",
			decl: `array[int,3] a={2,0,1}; qubit[3] q;`,
			call: `x q[a[-3]];`,
			qubits: [][]ir.Qubit{
				{2},
			},
		},
		{
			name: "arrayElementConversion",
			decl: `array[uint[2],2] a={0,5}; qubit[2] q;`,
			call: `x q[a[1]];`,
			qubits: [][]ir.Qubit{
				{1},
			},
		},
		{
			name: "arrayIndices",
			decl: `array[int,2,2] a={{0,1},{2,3}}; qubit[4] q;`,
			call: `x q[a[-1,0]]; x q[a[0][1]];`,
			qubits: [][]ir.Qubit{
				{2},
				{1},
			},
		},
		{
			name: "arraySliceCopy",
			decl: `array[int,2,2] a={{0,1},{2,3}}; array[int,2] b=a[1:-1:0,1]; qubit[4] q;`,
			call: `x q[b[0]]; x q[b[1]];`,
			qubits: [][]ir.Qubit{
				{3},
				{1},
			},
		},
		{
			name: "bitArrayIndex",
			decl: `array[bit[2],2] a={"01","10"}; qubit[3] q;`,
			call: `x q[uint[2](a[1])];`,
			qubits: [][]ir.Qubit{
				{2},
			},
		},
		{
			name: "runtimeArrayIndex",
			decl: `def f(qubit a) -> int { U(pi,0,pi) a; return 1; } array[int,2] a={0,1}; qubit[2] q;`,
			call: `rx(a[f(q[1])]) q[0];`,
			qubits: [][]ir.Qubit{
				{1},
				{0},
			},
		},
		{
			name: "readonlyArray",
			decl: `def f(readonly array[int,2] a, qubit b) { U(a[0],0,0) b; } array[int,2] a={1,0}; qubit[2] q;`,
			call: `f(a,q[0]); x q[a[0]];`,
			qubits: [][]ir.Qubit{
				{0},
				{1},
			},
		},
		{
			name: "zeroArrayElement",
			decl: `array[int,2] a={1,0}; qubit[2] q;`,
			call: `x q[a[1]];`,
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "scalarBitArrayElement",
			decl: `array[bit,2] a={true,false}; qubit[2] q;`,
			call: `x q[int(a[0])];`,
			qubits: [][]ir.Qubit{
				{1},
			},
		},
		{
			name: "arrayCopyBeforeMutableSlice",
			decl: `def f(mutable array[int,1] v, qubit b) { v[0]=0; } array[int,2] a={1,0}; array[int,2] copy=a; qubit[2] q;`,
			call: `f(a[0:0],q[0]); x q[copy[0]];`,
			qubits: [][]ir.Qubit{
				{0},
				{1},
			},
		},
		{
			name: "staticAndDynamicElements",
			decl: `qubit[2] q; bit c=measure q[0]; array[int,2] a={int(c),1};`,
			call: `x q[a[1]];`,
			qubits: [][]ir.Qubit{
				{0},
				{1},
			},
		},
		{
			name: "arrayIndexQuantumCallOnce",
			decl: `def idx(qubit a) -> int { U(pi,0,pi) a; return 1; } array[int,2,2] a={{0,1},{1,0}}; qubit[2] q;`,
			call: `array[int,2] col=a[0:1,idx(q[0])]; rx(col[0]) q[1];`,
			qubits: [][]ir.Qubit{
				{0},
				{1},
			},
		},
		{
			name: "arrayInitializerBeforeMeasurement",
			decl: "def f(qubit a) -> int { U(pi,0,pi) a; return 1; } qubit q;",
			call: "array[int,1] a={f(q)}; bit c = measure q;",
			qubits: [][]ir.Qubit{
				{0},
				{0},
			},
		},
		{
			name: "arrayElementParameter",
			decl: "array[int,2] a = {0,1}; qubit q;",
			call: "rx(a[1]) q;",
			qubits: [][]ir.Qubit{
				{0},
			},
		},
	}

	for _, c := range cases {
		text := `include "stdgates.inc"; ` + c.decl + c.call
		circuit, err := compiler.Compile(text)
		if err != nil {
			t.Errorf("%s: Compile(%q): %v", c.name, text, err)
			continue
		}

		result, err := resolver.Resolve(circuit)
		if err != nil {
			t.Errorf("%s: Resolve(%q): %v", c.name, text, err)
			continue
		}

		ops := result.Ops
		if len(ops) != len(c.qubits) {
			t.Errorf("%s: operations=%d, want=%d", c.name, len(ops), len(c.qubits))
			continue
		}

		for i, op := range ops {
			if !slices.Equal(op.QubitIDs(), c.qubits[i]) {
				t.Errorf("%s: operation[%d] qubits=%v, want=%v", c.name, i, op.QubitIDs(), c.qubits[i])
			}
		}
	}
}

func TestResolve_invalidArray(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "candidateLosesLastOne",
			text: `qubit[3] q; bit v=measure q[0]; array[bit,2,3] a={"001","110"}; array[bit,1,3] b={a[int(v)]}; b[0,0]=measure q[1]; b[0,1]=0; x q[int(bool(b[0]))];`,
			want: "static number",
		},
		{
			name: "sliceOmitsPossibleOne",
			text: `qubit[3] q; bit v=measure q[0]; array[bit,2,3] a={"010","001"}; bit[3] b=a[int(v)]; x q[int(bool(b[{0,1,1}]))];`,
			want: "static number",
		},
		{
			name: "shiftDropsPossibleOne",
			text: `qubit[3] q; bit v=measure q[0]; array[bit,2,3] a={"010","001"}; bit[3] b=a[int(v)]; x q[int(bool(b >> 1))];`,
			want: "static number",
		},
		{
			name: "truncatePossibleOne",
			text: `qubit[3] q; bit v=measure q[0]; array[bit,2,3] a={"010","001"}; bit[3] b=a[int(v)]; x q[int(bool(uint[1](uint[3](b))))];`,
			want: "static number",
		},
		{
			name: "overwritePossibleOne",
			text: `qubit[3] q; bit v=measure q[0]; array[bit,2,3] a={"010","001"}; bit[3] b=a[int(v)]; b[0]=measure q[1]; b[1]=0; x q[int(bool(b))];`,
			want: "static number",
		},
		{
			name: "andClearsRow",
			text: `qubit[3] q; bit v=measure q[0]; array[bit,2,3] a={"010","001"}; array[bit,3] b=a[int(v)]; b &= measure q; x q[int(bool(b))];`,
			want: "static number",
		},
		{
			name: "snapshotMaySelectZeroRow",
			text: `
				qubit[2] q;
				bit v=measure q[0];
				array[bit,2,2] a={{1,0},{0,1}};
				array[bit,1,2] c={a[int(v)]};
				array[bit,2,1,2] d={c,{"00"}};
				array[bit,1,2] e=d[int(v)];
				x q[int(bool(e[0]))];
			`,
			want: "static number",
		},
		{
			name: "unpackedRowAfterMeasurement",
			text: `
				qubit[2] q;
				bit v=measure q[0];
				array[bit,2,2] a={{1,0},{0,1}};
				array[bit,1,2] c={a[int(v)]};
				array[bit[2],1] d=array[bit[2],1](c);
				d[0][0]=measure q[1];
				array[bit,1,2] e=array[bit,1,2](d);
				x q[int(bool(e[0]))];
			`,
			want: "static number",
		},
		{
			name: "measuredNonzeroRow",
			text: `
				qubit[2] q;
				bit v=measure q[0];
				array[bit,2,2] a={{1,0},{0,1}};
				array[bit,1,2] c={a[int(v)]};
				c[0,1]=measure q[1]; x q[int(bool(c[0]))];
			`,
			want: "static number",
		},
		{
			name: "partialNonzeroRow",
			text: `
				qubit[2] q;
				bit v=measure q[0];
				array[bit,2,2] a={{1,0},{0,1}};
				array[bit,1,2] c={a[int(v)]};
				x q[int(bool(c[0,0:0]))];
			`,
			want: "static number",
		},
		{
			name: "overwrittenNonzeroRow",
			text: `
				qubit[2] q;
				bit v=measure q[0];
				array[bit,2,2] a={{1,0},{0,1}};
				array[bit,1,2] c={a[int(v)]};
				c[0,0]=0; x q[int(bool(c[0]))];
			`,
			want: "static number",
		},
		{
			name: "copiedRowStillDependsOnMeasurement",
			text: `qubit[2] q; bit[2] v=measure q; array[bit,2,2] a={v,"01"}; array[bit,2,2] b=a[:]; x q[int(b[0,1])];`,
			want: "static number",
		},
		{
			name: "registerRowWidthMismatch",
			text: `bit[2] v="10"; array[bit,1,3] a={v};`,
			want: "array size mismatch",
		},
		{
			name: "measuredRegisterRowIndex",
			text: `qubit[2] q; bit[2] v="10"; v[1]=measure q[0]; array[bit,1,2] a={v}; x q[int(a[0,1])];`,
			want: "static number",
		},
		{
			name: "partialVector",
			text: `qubit[2] q; bit b; array[bit[2],2] a={"01","10"}; b=measure q[0]; x q[int(bool(a[int(b)][0:0]))];`,
			want: "static number",
		},
		{
			name: "maskedCandidate",
			text: `qubit[2] q; bit b; array[uint[2],2] a={1,2}; b=measure q[0]; x q[int(bool(a[int(b)]&1))];`,
			want: "static number",
		},
		{
			name: "mixedFloat",
			text: `qubit[2] q; bit b; array[float,2] a={0.,2.}; b=measure q[0]; x q[int(bool(a[int(b)]))];`,
			want: "static number",
		},
		{
			name: "mixedRow",
			text: `qubit[2] q; bit b; array[bit,2,2] a={{0,1},{0,0}}; b=measure q[0]; x q[int(bool(a[int(b)]))];`,
			want: "static number",
		},
		{
			name: "changedRange",
			text: `qubit[2] q; bit b; array[int,2,3] a={{0,1,1},{0,1,1}}; b=measure q[0]; x q[int(a[int(b),0:1][int(b)])];`,
			want: "static number",
		},
		{
			name: "differentTruthValues",
			text: `qubit[2] q; bit b; array[bool,2] a={false,true}; b=measure q[0]; x q[int(a[int(b)])];`,
			want: "static number",
		},
		{
			name: "narrowingMayProduceZero",
			text: `qubit[2] q; bit b; array[uint[2],2] a={1,2}; b=measure q[0]; x q[int(bool(uint[1](a[int(b)])))];`,
			want: "static number",
		},
		{
			name: "runtimeRowChanged",
			text: `qubit[2] q; bit b; array[uint[2],2,2] a={{0,1},{2,3}}; b=measure q[0]; a[1][1][1]=measure q[1]; x q[int(a[int(b)][1]&1)];`,
			want: "static number",
		},
		{
			name: "nonzeroBeforeMeasurement",
			text: `qubit[2] q; bit b; array[uint[2],2] a={1,2}; b=measure q[0]; a[0][1]=measure q[0]; x q[int(bool(a[int(b)]))];`,
			want: "static number",
		},
		{
			name: "maybeZeroArrayCell",
			text: `qubit[2] q; array[uint[2],1] a={1}; a[0][1]=measure q[0]; x q[int(array[bool,1](a)[0])];`,
			want: "static number",
		},
		{
			name: "commonBitOverwritten",
			text: `qubit[2] q; bit b; array[uint[2],2] a={1,3}; b=measure q[0]; a[0][1]=measure q[0]; x q[uint[1](a[int(b)][1])];`,
			want: "static number",
		},
		{
			name: "registerToIntegerArray",
			text: `bit[2] b="01"; array[int,2] a=array[int,2](b);`,
			want: "expected array initializer",
		},
		{
			name: "propagateUnknownSign",
			text: `qubit[2] q; array[int[2],1] b={-1}; b[0][0]=measure q[0]; x q[uint[1](array[uint[3],1](b)[0][0])];`,
			want: "static number",
		},
		{
			name: "measuredColumnAfterReverse",
			text: `qubit[2] q; array[bit,2,3] a={{0,0,0},{1,0,1}};
				a[1:-1:0,2:-1:0][0,0:1]=measure q; x q[int(a[1,2])];`,
			want: "static number",
		},
		{
			name: "castForwardedRegister",
			text: `def setbit(mutable array[bit,2] a,qubit c)->int{a[1]=1;return 2;}
				def flip(qubit t)->int{x t;return 1;}
				def g(mutable array[bit,2] a,qubit[2] c,qubit[flip(c[int(array[bit,setbit(a,c[0])](a)[1])])] t){}
				qubit[3] q; bit[2] b="00"; g(b,q[0:1],q[2:2]);`,
			want: "array size requires a constant expression",
		},
		{
			name: "measuredBitAfterRegisterCopy",
			text: `qubit[2] q; array[bit[2],1] a={"01"}; a[0][0]=measure q[0]; bit[2] b=a[0]; b[1]=measure q[1]; x q[int(b[1])];`,
			want: "static number",
		},
		{
			name: "mutableBitRowInSignature",
			text: `def setbit(mutable array[bit,2] b,qubit c)->int{b[1]=1;return 1;}
				def flip(qubit t)->int{x t;return 1;}
				def g(readonly array[bit[2],1] a,mutable array[bit,2] b,qubit[2] c,qubit[setbit(b,c[0])+flip(c[uint[2](a[0])])-1] t){}
				qubit[3] q; array[bit[2],1] a; g(a,a[0],q[0:1],q[2:2]);`,
			want: "qubit size requires a constant expression",
		},
		{
			name: "aliasedBitRowInSignature",
			text: `def setbit(mutable array[bit[2],1] a,qubit c)->int{a[0]="01";return 1;}
				def flip(qubit t)->int{x t;return 1;}
				def g(mutable array[bit[2],1] a,readonly array[bit,2] b,qubit[2] c,qubit[setbit(a,c[0])+flip(c[uint[2](b)])-1] t){}
				qubit[3] q; array[bit[2],1] a; g(a,a[0],q[0:1],q[2:2]);`,
			want: "qubit size requires a constant expression",
		},
		{
			name: "knownSizeAfterDisjointArgumentWrite",
			text: `def f(mutable array[bit,1] a,qubit c)->int{a[0]=true;return 0;}
				def g(readonly array[bit,1] b,int k,qubit[2] t){}
				qubit[2] q; array[bit[2],1] v={"01"}; g(v[0][1:1],f(v[0][0:0],q[0]),q[0:0]);`,
			want: "qubit array size mismatch",
		},
		{
			name: "measuredCopyOfPartialWord",
			text: `qubit[2] q; array[uint[2],1] a={1}; a[0][0]=measure q[0];
				uint[2] w=a[0]; w[1]=measure q[0]; x q[uint[1](w[1])];`,
			want: "static number",
		},
		{
			name: "computedPartialWord",
			text: `qubit[2] q; array[uint[2],1] a={1}; a[0][0]=measure q[0]; x q[uint[1]((a[0]+uint[2](1))[1])];`,
			want: "static number",
		},
		{
			name: "partialBitRowAfterLaterWrite",
			text: `def f(mutable array[bit,1] a,qubit c)->int{a[0]=true;return 2;}
				qubit[2] q; array[bit[2],1] v={"01"}; v[0][0]=measure q[0];
				f(v[0][1:1],q[0]); array[bit,2] b=array[bit,2](v[0]); x q[int(b[1])];`,
			want: "static number",
		},
		{
			name: "measuredBitInWord",
			text: `qubit[2] q; array[uint[2],2] v={1,0}; v[0][0]=measure q[0]; x q[uint[1](v[0][0])];`,
			want: "static number",
		},
		{
			name: "modifiedBitInSlice",
			text: `def f(mutable array[bit,1] a,qubit c){a[0]=true;} qubit[2] q; array[bit[2],2] v={"01","10"}; f(v[0][0:0],q[0]); x q[int(v[0][0])];`,
			want: "static number",
		},
		{
			name: "twoBitWrites",
			text: `qubit[2] q; array[bit[3],2] v; v[0][0]=measure q[0]; v[0][2]=measure q[1]; x q[int(v[0][0])];`,
			want: "static number",
		},
		{
			name: "bitRowMutatedBeforeCast",
			text: `def f(mutable array[bit[2],2] a,qubit c)->int{a[0]="01";return 2;} qubit[2] q; array[bit[2],2] a; f(a,q[1]); array[bit,2] b=array[bit,2](a[0]); x q[uint[2](b)];`,
			want: "static number",
		},
		{
			name: "sliceMutatedBeforeCast",
			text: `def f(mutable array[int,2] a,qubit c)->int{a[0]=1;return 2;} qubit[2] q; array[int,2] a; f(a,q[1]); array[int,2] b=array[int,2](a[:]); x q[b[0]];`,
			want: "static number",
		},
		{
			name: "signatureReadonlyForward",
			text: `def f(mutable array[int,2] a,qubit c)->int{return 2;} def g(readonly array[int,2] a,qubit c,qubit[f(a,c)] b){} array[int,2] v; qubit[3] q; g(v,q[0],q[1:2]);`,
			want: "readonly",
		},
		{
			name: "dynamicRowAfterUnpack",
			text: `qubit[2] q; array[bit[2],2] v; x q[0]; v[0]=measure q; array[bit,2,2] b=array[bit,2,2](v); bit k=measure q[1]; x q[int(b[int(k)][0])];`,
			want: "static number",
		},
		{
			name: "scalarBeforeMutableArgument",
			text: `def f(mutable array[bit,2] a,qubit b)->int{a[0]=true;return 1;} def g(int n,int k,qubit[1] q){} qubit[2] q; array[bit,2] a={false,true}; g(uint[2](a),f(a,q[0]),q);`,
			want: "qubit array size mismatch",
		},
		{
			name: "dynamicRowKnownAxisMismatch",
			text: `def dim(qubit a)->int{return 2;} qubit q; array[int,2,2] a; array[int,1,2,3] b={a};`,
			want: "array size mismatch: got=2, want=3",
		},
		{
			name: "unpackMeasuredRow",
			text: `qubit[2] q; array[bit[2],2] a; a[0]=measure q; array[bit,2,2] b=array[bit,2,2](a); x q[int(b[0,0])];`,
			want: "static number",
		},
		{
			name: "castWrongVectorWidth",
			text: `array[bit[2],2] a; array[bit,2,3] b=array[bit,2,3](a);`,
			want: "array size mismatch",
		},
		{
			name: "nestedMeasuredRow",
			text: `qubit[2] q; array[bit,2] v={false,false}; x q[0]; v[0]=measure q[0]; array[bit,1,2] b={v}; x q[int(b[0,0])];`,
			want: "static number",
		},
		{
			name: "nestedMutableRow",
			text: `def f(mutable array[int,1] a,qubit c){a[0]=1;} qubit[2] q; array[int,2] v={0,0}; f(v[0:0],q[0]); array[int,1,2] b={v}; x q[b[0,0]];`,
			want: "static number",
		},
		{
			name: "temporaryRowCopy",
			text: `def setbit(mutable array[bit,2] a,qubit c){a[1]=1;}
				qubit[2] q; array[bit[2],1] a={"00"}; setbit(array[bit[2],1](a)[0],q[1]);`,
			want: "requires an array reference",
		},
		{
			name: "duplicateRowBits",
			text: `def f(mutable array[bit,2] a,qubit b){} array[bit[2],1] v; qubit q; f(v[0][{0,0}],q);`,
			want: "overlapping mutable",
		},
		{
			name: "castWordSlice",
			text: `def f(readonly array[bit,2] a,qubit b){} array[uint[2],1] v; qubit q; f(array[uint[2],1](v)[0][0:1],q);`,
			want: "array reference",
		},
		{
			name: "measuredBitArrayAsIndex",
			text: `qubit[2] q; array[bit,2] v={false,true}; v[0]=measure q[0]; x q[uint[2](v)];`,
			want: "static number",
		},
		{
			name: "measuredArrayIndex",
			text: `qubit[2] q; array[bit[2],2] a={"01","00"}; a[1]=measure q; x q[uint[2](a[1])];`,
			want: "static number",
		},
		{
			name: "measuredColumnIndex",
			text: `qubit[2] q; array[bit,2,2] a; a[0:1,1]=measure q; x q[int(a[0][1])];`,
			want: "static number",
		},
		{
			name: "registerArrayToUnsizedInteger",
			text: `array[bit[2],1] a={"01"}; array[uint,1] b=array[uint,1](a);`,
			want: "explicit uint width",
		},
		{
			name: "unsizedIntegerArrayToRegister",
			text: `array[int,1] a={1}; array[bit[2],1] b=array[bit[2],1](a);`,
			want: "explicit int width",
		},
		{
			name: "runtimeCastDimension",
			text: `def size() -> int { return 2; } array[int,2] a; array[int,2] b=array[int,size()](a);`,
			want: "array size requires a constant",
		},
		{
			name: "runtimeParameterDimension",
			text: `def f(int n, readonly array[int,n] a) {}`,
			want: "array size requires a constant",
		},
		{
			name: "skippedCastDimension",
			text: `array[int,2] a; int n=2; if(false){int x=array[int,n](a)[0];}`,
			want: "array size requires a constant",
		},
		{
			name: "packRowsIntoIntegers",
			text: `array[bit,2,2] a={"01","10"}; array[uint[2],2] b=array[uint[2],2](a);`,
			want: "array rank mismatch",
		},
		{
			name: "packIntoScalarBits",
			text: `array[bit,2,1] a; if(false){array[bit,2](a);}`,
			want: "array rank mismatch",
		},
		{
			name: "arrayCastWrongDimension",
			text: `array[int,2] a; array[float,3] b=array[float,3](a);`,
			want: "array size mismatch",
		},
		{
			name: "arrayCastBitToFloat",
			text: `array[bit,2] a={true,false}; array[float,2] b=array[float,2](a);`,
			want: "cannot convert bit",
		},
		{
			name: "mutableInput",
			text: `def f(mutable array[bit,2] a,qubit c){} input bit[2] v; qubit q; f(v,q);`,
			want: "readonly",
		},
		{
			name: "overlappingRowAndColumn",
			text: `def f(mutable array[int,2] a,mutable array[int,2] b,qubit c){} qubit q; array[int,2,2] v; f(v[0:1][0],v[0:1,0],q);`,
			want: "overlapping mutable",
		},
		{
			name: "overlappingRegisterSlices",
			text: `def f(mutable array[bit,2] a,mutable array[bit,2] b,qubit c){} qubit q; bit[4] v; f(v[0:2][1:2],v[{2,3}],q);`,
			want: "overlapping mutable",
		},
		{
			name: "uncalledFractionalRank",
			text: `def f(readonly array[int,#dim=1.5] a){}`,
			want: "expected an integer",
		},
		{
			name: "arrayParameterWidthAndLength",
			text: `def dim(qubit t) -> int { U(pi,0,pi) t; return 2; }
				def f(qubit[2] b, readonly array[int[dim(b[1])],dim(b[0])] a) {}
				qubit[2] q; array[int[2],2] a; f(q,a);`,
			want: "constant expression",
		},
		{
			name: "arrayParameterRank",
			text: `def dim(qubit t) -> int { U(pi,0,pi) t; return 2; }
				def f(qubit b, readonly array[int,#dim=dim(b)] a) {}
				qubit[2] q; array[int,1,1] a; f(q[1],a);`,
			want: "constant expression",
		},
		{
			name: "arraySize",
			text: `array[int,2] a={1,2}; qubit[a[1]] q; x q;`,
			want: "constant expression",
		},
		{
			name: "arrayTypeAndInitializerOrder",
			text: `def f(qubit a) -> int { U(pi,0,pi) a; return 1; } qubit[3] q; array[int[f(q[1])],f(q[0])] a = {f(q[2])};`,
			want: "constant expression",
		},
		{
			name: "dynamicBitArrayElementWidth",
			text: `def f(qubit a) -> int { U(pi,0,pi) a; return 2; } qubit q; array[bit[f(q)],1] a; bit[2] b = a[0]; bit[2] c = b & a[0];`,
			want: "constant expression",
		},
		{
			name: "scalarMeasurementToBitVector",
			text: `qubit q; array[bit[1],2] a; a[0]=measure q;`,
			want: "measurement size mismatch",
		},
		{
			name: "mutableOverlap",
			text: `def f(mutable array[int,2] a,mutable array[int,2] b,qubit c){} qubit q; array[int,3] v; f(v[0:1],v[1:2],q);`,
			want: "overlapping mutable",
		},
		{
			name: "mutableDuplicateBit",
			text: `def f(mutable array[bit,2] a,qubit c){} qubit q; bit[2] v; f(v[{0,0}],q);`,
			want: "overlapping mutable",
		},
		{
			name: "mutableConstantRegister",
			text: `def f(mutable array[bit,2] a,qubit c){} qubit q; const bit[2] v="01"; f(v[0:1],q);`,
			want: "readonly",
		},
		{
			name: "mutableLiteral",
			text: `def f(mutable array[bit,2] a,qubit c){} qubit q; f("10",q);`,
			want: "array reference",
		},
		{
			name: "mutableWord",
			text: `def f(mutable array[bit,2] a,qubit c){} qubit q; uint[2] v; f(v[0:1],q);`,
			want: "array reference",
		},
		{
			name: "arrayInitializerElementType",
			text: `array[float,2] a = {1.9,2.1}; array[int,2] b = a;`,
			want: "array element type",
		},
		{
			name: "nestedArrayInitializerWidth",
			text: `array[int[4],2] a; array[int[8],1,2] b = {a};`,
			want: "width mismatch",
		},
		{
			name: "arrayParameterSliceLength",
			text: `def f(readonly array[int,2] a, qubit b) {} array[int,3] a; qubit q; f(a[0:0],q);`,
			want: "array dimension mismatch",
		},
		{
			name: "arrayParameterDimensions",
			text: `def f(mutable array[int,2] a, qubit b) {} array[int,2,1] a; qubit q; f(a,q);`,
			want: "array rank mismatch",
		},
		{
			name: "arrayParameterExplicitRank",
			text: `def f(readonly array[int,#dim=2] a, qubit b) {} array[int,2] a; qubit q; f(a,q);`,
			want: "array rank mismatch",
		},
		{
			name: "arrayParameterElementType",
			text: `def f(readonly array[int,2] a, qubit b) {} array[float,2] a; qubit q; f(a,q);`,
			want: "array element type mismatch",
		},
		{
			name: "arrayParameterElementWidth",
			text: `def f(mutable array[int[4],2] a, qubit b) {} array[int[2],2] a; qubit q; f(a,q);`,
			want: "array element type mismatch",
		},
		{
			name: "defaultArrayCopyWidth",
			text: `array[uint[2],2] a; array[bit[3],2] b=a;`,
			want: "width mismatch",
		},
		{
			name: "inferredArrayBound",
			text: `def f(qubit a) -> int { return 1; } qubit q; array[int,1] a={1}; rx(a[1]) q;`,
			want: "out of range",
		},
		{
			name: "emptyArrayRuntimeIndex",
			text: `qubit q; bit b=measure q; array[int,0] a; rx(a[int(b)]) q;`,
			want: "out of range",
		},
		{
			name: "raggedInferredDimension",
			text: `def f(qubit a) -> int { return 1; } qubit q; array[int,2,1] a={{1},{1,2}};`,
			want: "array size mismatch",
		},
		{
			name: "arrayBitIndex",
			text: `bit b; array[int,2] a; qubit q; rx(a[b]) q;`,
			want: "expected an integer",
		},
		{
			name: "arrayFloatIndex",
			text: `float n; array[int,2] a; qubit q; rx(a[n]) q;`,
			want: "expected an integer",
		},
		{
			name: "arrayIndexOutOfRange",
			text: `array[int,2] a={0,1}; qubit q; rx(a[2]) q;`,
			want: "out of range",
		},
		{
			name: "arrayNegativeOutOfRange",
			text: `array[int,2] a; qubit q; rx(a[-3]) q;`,
			want: "out of range",
		},
		{
			name: "arrayRangeOutOfRange",
			text: `array[int,2] a; array[int,2] b=a[0:2];`,
			want: "out of range",
		},
		{
			name: "arrayTooManyIndices",
			text: `array[int,2] a; qubit q; rx(a[0,0]) q;`,
			want: "too many array indices",
		},
		{
			name: "arraySetIndex",
			text: `array[int,2] a; array[int,2] b=a[{0,1}];`,
			want: "set indexing",
		},
		{
			name: "shortArray",
			text: `array[int,2] a={1};`,
			want: "array size mismatch",
		},
		{
			name: "longArray",
			text: `array[int,1] a={1,2};`,
			want: "array size mismatch",
		},
		{
			name: "raggedArray",
			text: `array[int,2,2] a={{1,2},{3}};`,
			want: "array size mismatch",
		},
		{
			name: "arrayMissingAxis",
			text: `array[int,2,2] a={1,2};`,
			want: "expected array",
		},
		{
			name: "arrayExtraAxis",
			text: `array[int,2] a={{1},{2}};`,
			want: "expected scalar",
		},
		{
			name: "arrayCopyMismatch",
			text: `array[int,2] a; array[int,3] b=a;`,
			want: "array assignment size mismatch",
		},
		{
			name: "negativeArrayDimension",
			text: `array[int,-1] a;`,
			want: "invalid size",
		},
		{
			name: "mutableArrayIndex",
			text: `def f(mutable array[int,2] a, qubit b) { a[0]=1; } array[int,2] a={0,1}; qubit[2] q; f(a,q[1]); x q[a[0]];`,
			want: "static number",
		},
		{
			name: "mutableSliceIndex",
			text: `def f(mutable array[int,1] v, qubit b) { v[0]=1; } array[int,2] a={0,1}; qubit[2] q; f(a[0:0],q[1]); x q[a[0]];`,
			want: "static number",
		},
		{
			name: "sliceCopyMismatch",
			text: `array[int,3] a={0,1,2}; array[int,3] b=a[0:1];`,
			want: "array assignment size mismatch",
		},
		{
			name: "arrayExtraIndex",
			text: `array[int,2] a={0,1}; qubit q; rx(a[0][0]) q;`,
			want: "cannot index",
		},
		{
			name: "arrayRowAsScalar",
			text: `array[int,2,2] a; int n=a[1];`,
			want: "expected scalar",
		},
		{
			name: "arrayParameter",
			text: `qubit q; array[int,2] a; rx(a) q;`,
			want: "expected a number",
		},
		{
			name: "arraySliceParameter",
			text: `qubit q; array[int,2] a; rx(a[0:1]) q;`,
			want: "expected a number",
		},
		{
			name: "arrayRowParameter",
			text: `array[int,2,2] a; gphase(a[0]);`,
			want: "expected a number",
		},
		{
			name: "invalidArrayElementWidth",
			text: `array[float[16],2] a;`,
			want: "unsupported float width 16",
		},
		{
			name: "arrayInBuiltinParameter",
			text: `qubit q; array[float,2] a; U(sin(a),0,0) q;`,
			want: "expected a number",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`include "stdgates.inc"; ` + c.text)
		if err != nil {
			t.Errorf("%s: Compile(%q): %v", c.name, c.text, err)
			continue
		}

		if _, err := resolver.Resolve(circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Resolve(%q): error=%v, want containing %q", c.name, c.text, err, c.want)
		}
	}
}
