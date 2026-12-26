package formatter_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/antlr4-go/antlr/v4"
	"github.com/itsubaki/qasm/formatter"
	"github.com/itsubaki/qasm/gen/parser"
	"github.com/itsubaki/qasm/listener"
	xparser "github.com/itsubaki/qasm/parser"
)

func ExampleFormat() {
	formatted, err := formatter.Format(`
		OPENQASM 3.0;include "stdgates.inc";

		gate bell a,b{h a;cx a,b;}

		qubit[2] q;bell q[0],q[1];
	`)
	if err != nil {
		panic(err)
	}

	fmt.Print(formatted)

	// Output:
	// OPENQASM 3.0;
	// include "stdgates.inc";
	//
	// gate bell a, b {
	//     h a;
	//     cx a, b;
	// }
	//
	// qubit[2] q;
	// bell q[0], q[1];
}

func ExampleFormatter_Format() {
	lexer := parser.Newqasm3Lexer(antlr.NewInputStream(`qubit q; if(true){reset q;}`))
	stream := antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel)
	p := parser.Newqasm3Parser(stream)
	tree := p.Program()

	f := formatter.New(stream)
	antlr.ParseTreeWalkerDefault.Walk(f, tree)

	fmt.Print(f.Format())

	// Output:
	// qubit q;
	// if (true) {
	//     reset q;
	// }
}

func TestFormat(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "empty",
			text: " \t\r\n\n",
			want: "",
		},
		{
			name: "explicitLineBreaks",
			text: `OPENQASM 3.0;
include "stdgates.inc";

gate bell a, b {
    h a;
    cx a, b;
}

qubit[2] q;
bell q[0], q[1];`,
			want: `OPENQASM 3.0;
include "stdgates.inc";

gate bell a, b {
    h a;
    cx a, b;
}

qubit[2] q;
bell q[0], q[1];
`,
		},
		{
			name: "multilineArguments",
			text: "U(\npi,\n0,\npi\n) q;",
			want: `U(
    pi,
    0,
    pi
) q;
`,
		},
		{
			name: "multilineExpression",
			text: "if(a){int n=(\n1+\n2\n);}",
			want: `if (a) {
    int n = (
        1 +
        2
    );
}
`,
		},
		{
			name: "multilineArray",
			text: "array[int,2] a={\n1,\n2,\n};",
			want: `array[int, 2] a = {
    1,
    2,
};
`,
		},
		{
			name: "elseOnSeparateLine",
			text: "if(a){x q;}\nelse{y q;}",
			want: `if (a) {
    x q;
}
else {
    y q;
}
`,
		},
		{
			name: "multipleBlankLines",
			text: "qubit q;\n\n\n// next\n\nnop q;",
			want: `qubit q;


// next

nop q;
`,
		},
		{
			name: "windowsBlankLine",
			text: "qubit q;\r\n\r\nnop q;",
			want: `qubit q;

nop q;
`,
		},
		{
			name: "emptyMultilineScope",
			text: "{\n\n}",
			want: `{

}
`,
		},
		{
			name: "consecutiveGates",
			text: `gate x q{U(pi,0,pi) q;gphase(-pi/2);}gate h q{U(pi/2.0,0,pi) q;gphase(-pi/4);}gate cx q0,q1{ctrl @ U(pi,0,pi) q0,q1;ctrl @ gphase(-pi/2) q0;}`,
			want: `gate x q {
    U(pi, 0, pi) q;
    gphase(-pi / 2);
}

gate h q {
    U(pi / 2.0, 0, pi) q;
    gphase(-pi / 4);
}

gate cx q0, q1 {
    ctrl @ U(pi, 0, pi) q0, q1;
    ctrl @ gphase(-pi / 2) q0;
}
`,
		},
		{
			name: "consecutiveConditionals",
			text: `if(m0&&!m1){x psi;}if(m0&&m1){x enc[0];}if(!m0&&m1){x enc[1];}`,
			want: `if (m0 && !m1) {
    x psi;
}

if (m0 && m1) {
    x enc[0];
}

if (!m0 && m1) {
    x enc[1];
}
`,
		},
		{
			name: "conditionalChainsInScope",
			text: `{if(a){x q;}else if(b){y q;}else{z q;}if(c){reset q;}}`,
			want: `{
    if (a) {
        x q;
    } else if (b) {
        y q;
    } else {
        z q;
    }

    if (c) {
        reset q;
    }
}
`,
		},
		{
			name: "conditionalComments",
			text: "if(a){x q;} // trailing\n// next condition\nif(b){y q;}",
			want: `if (a) {
    x q;
} // trailing

// next condition
if (b) {
    y q;
}
`,
		},
		{
			name: "gateCommentsAndAnnotations",
			text: "gate x q {} // trailing\n// next gate\n@vendor.tag\ngate h q {}",
			want: `gate x q {} // trailing

// next gate
@vendor.tag
gate h q {}
`,
		},
		{
			name: "gateBlankLinesPreserved",
			text: "gate x q {}\n\n\ngate h q {}",
			want: `gate x q {}


gate h q {}
`,
		},
		{
			name: "gatesInScope",
			text: `{gate x q{} gate h q{}}`,
			want: `{
    gate x q {}

    gate h q {}
}
`,
		},
		{
			name: "versionAndIncludes",
			text: `OPENQASM 3.0; include "lib with spaces.inc"; defcalgrammar 'openpulse';`,
			want: `OPENQASM 3.0;
include "lib with spaces.inc";
defcalgrammar 'openpulse';
`,
		},
		{
			name: "declarations",
			text: `input float[64] theta; output bit[2] b; const int n=2; qubit[n] q; qreg old[2]; creg c[2];`,
			want: `input float[64] theta;
output bit[2] b;
const int n = 2;
qubit[n] q;
qreg old[2];
creg c[2];
`,
		},
		{
			name: "gateAndModifiers",
			text: `gate g(a,b) c,t{ctrl(2) @ inv @ pow(-a) @ U(a,b,0) c,t,$0;nop;barrier c,t;} g(1,2)[10ns] $0,$1;`,
			want: `gate g(a, b) c, t {
    ctrl(2) @ inv @ pow(-a) @ U(a, b, 0) c, t, $0;
    nop;
    barrier c, t;
}
g(1, 2)[10ns] $0, $1;
`,
		},
		{
			name: "functionsAndTypes",
			text: `extern f(float[64],readonly array[int, #dim=2],creg[2])->int; def g(qubit[2] q,mutable array[float,2,3] a)->bit{ return measure q[0];}`,
			want: `extern f(float[64], readonly array[int, #dim = 2], creg[2]) -> int;
def g(qubit[2] q, mutable array[float, 2, 3] a) -> bit {
    return measure q[0];
}
`,
		},
		{
			name: "operators",
			text: `int a=+ +1- -2**-3; bool b=!(a<2)&&true||false; a<<=1; a=~a&3^2|1;`,
			want: `int a = + +1 - -2 ** -3;
bool b = !(a < 2) && true || false;
a <<= 1;
a = ~a & 3 ^ 2 | 1;
`,
		},
		{
			name: "arraysAndSets",
			text: `array[int,2,2] a={{1,2,},{3,4}}; let b=q[{0,2}]++q[1:2:5]; a[0,1]=int[32](f(1,2));`,
			want: `array[int, 2, 2] a = {{1, 2,}, {3, 4}};
let b = q[{0, 2}] ++ q[1:2:5];
a[0, 1] = int[32](f(1, 2));
`,
		},
		{
			name: "conditionals",
			text: `if(a){if(b){x q;}else{y q;}}else if(c) {z q;}else{reset q;}`,
			want: `if (a) {
    if (b) {
        x q;
    } else {
        y q;
    }
} else if (c) {
    z q;
} else {
    reset q;
}
`,
		},
		{
			name: "unbracedBodies",
			text: `if(a) if(b) x q; else y q; else if(c) z q; else reset q;`,
			want: `if (a)
    if (b)
        x q;
    else
        y q;
else if (c)
    z q;
else
    reset q;
`,
		},
		{
			name: "loops",
			text: `for int i in [0:2:8]{while(i>0) i-=1; continue;} for uint i in {1,2} x q[i];`,
			want: `for int i in [0:2:8] {
    while (i > 0)
        i -= 1;
    continue;
}
for uint i in {1, 2}
    x q[i];
`,
		},
		{
			name: "switch",
			text: `switch(a){case 1,2{x q;} default{break;}} end;`,
			want: `switch (a) {
    case 1, 2 {
        x q;
    }
    default {
        break;
    }
}
end;
`,
		},
		{
			name: "scopesAndEmptyBlocks",
			text: `{} {qubit q; {nop q;}} gate g q {} if(a){}else{} switch(a){}`,
			want: `{}
{
    qubit q;
    {
        nop q;
    }
}
gate g q {}
if (a) {} else {}
switch (a) {}
`,
		},
		{
			name: "durationAndBox",
			text: `duration d=durationof({x $0; delay[2 ns] $0;}); box[1us]{delay[d] $0;}`,
			want: `duration d = durationof({
    x $0;
    delay[2 ns] $0;
});
box[1us] {
    delay[d] $0;
}
`,
		},
		{
			name: "measureAndQuantumCall",
			text: `bit b=measure q; measure q->b; b=capture(1) q; capture q->b; def f(qubit q)->bit{return capture q;}`,
			want: `bit b = measure q;
measure q -> b;
b = capture(1) q;
capture q -> b;
def f(qubit q) -> bit {
    return capture q;
}
`,
		},
		{
			name: "literals",
			text: `complex[float[64]] z=2 im; bit[4] b="10_01"; float α=.5e+2; uint x=0xF_F;`,
			want: `complex[float[64]] z = 2 im;
bit[4] b = "10_01";
float α = .5e+2;
uint x = 0xF_F;
`,
		},
		{
			name: "directives",
			text: "#pragma vendor.some   payload // raw\n@vendor.tag preserve   spaces\n@empty\nqubit q;",
			want: `#pragma vendor.some   payload // raw
@vendor.tag preserve   spaces
@empty
qubit q;
`,
		},
		{
			name: "comments",
			text: "// heading\r\nqubit q;// tail\r\n/* block\n * content */\nx /* operand */ q; /* after */ y q; // eof",
			want: `// heading
qubit q; // tail
/* block
 * content */
x /* operand */ q; /* after */
y q; // eof
`,
		},
		{
			name: "commentsInBlocks",
			text: "if(a){ // start\n// body\nx q; // done\n} /* branch */ else { /* empty */ }",
			want: `if (a) { // start
    // body
    x q; // done
} /* branch */ else { /* empty */ }
`,
		},
		{
			name: "blockCommentBeforeStatement",
			text: `if(a){/* first */x q;}`,
			want: `if (a) { /* first */
    x q;
}
`,
		},
		{
			name: "unbracedBodyComment",
			text: "while(a)\n// body\nx q;",
			want: `while (a)
    // body
    x q;
`,
		},
		{
			name: "commentOnly",
			text: "// first\n\n/* second */",
			want: `// first

/* second */
`,
		},
		{
			name: "calibration",
			text: "cal{\n  play(frame, waveform);\n  if (x) { raw(); }\n}\ndefcal capture(float[64] a) $0->bit{  return capture_v2(frame);  }cal{}",
			want: `cal {
  play(frame, waveform);
  if (x) { raw(); }
}
defcal capture(float[64] a) $0 -> bit {  return capture_v2(frame);  }
cal {}
`,
		},
	}

	for _, c := range cases {
		formatted, err := formatter.Format(c.text)
		if err != nil {
			t.Errorf("%s: format: %v", c.name, err)
			continue
		}

		if formatted != c.want {
			t.Errorf("%s: got=%q, want=%q", c.name, formatted, c.want)
		}

		if _, err := xparser.Parse(formatted); err != nil {
			t.Errorf("%s: formatted source is invalid: %v", c.name, err)
		}

		if again, err := formatter.Format(formatted); err != nil || again != c.want {
			t.Errorf("%s: second format=%q, err=%v, want=%q", c.name, again, err, c.want)
		}
	}
}

func TestFormat_syntaxError(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "syntax",
			text: `qubit[ q;`,
			want: `1:8: mismatched input ';' expecting ']'`,
		},
		{
			name: "lexical",
			text: "qubit q;\n$ U(pi, 0, pi) q;",
			want: "2:0: token recognition error",
		},
		{
			name: "unclosedScope",
			text: `if (true) { nop;`,
			want: "expecting",
		},
		{
			name: "missingDirectivePayload",
			text: "pragma\n",
			want: "RemainingLineContent",
		},
	}

	for _, c := range cases {
		formatted, err := formatter.Format(c.text)
		if _, ok := errors.AsType[*listener.SyntaxError](err); !ok {
			t.Errorf("%s: got=%v, want SyntaxError", c.name, err)
			continue
		}

		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got=%v, want=%q", c.name, err, c.want)
		}

		if formatted != "" {
			t.Errorf("%s: got=%q, want empty output", c.name, formatted)
		}
	}
}

func TestFormatter_Format(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "block",
			text: `if(true){nop;}`,
			want: `if (true) {
    nop;
}
`,
		},
		{
			name: "comment",
			text: "qubit q; // preserved",
			want: `qubit q; // preserved
`,
		},
	}

	for _, c := range cases {
		lexer := parser.Newqasm3Lexer(antlr.NewInputStream(c.text))
		stream := antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel)
		p := parser.Newqasm3Parser(stream)
		tree := p.Program()

		f := formatter.New(stream)
		antlr.ParseTreeWalkerDefault.Walk(f, tree)
		if got := f.Format(); got != c.want {
			t.Errorf("%s: got=%q, want=%q", c.name, got, c.want)
		}

		if got := f.Format(); got != c.want {
			t.Errorf("%s: repeated format=%q, want=%q", c.name, got, c.want)
		}
	}
}
