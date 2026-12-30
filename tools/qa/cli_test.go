package qa

import (
	"context"
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCLI(t *testing.T) {
	t.Chdir("../..")

	binary := filepath.Join(t.TempDir(), "qasm")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}

	run := func(input string, code int, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()

		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.CombinedOutput()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code {
			t.Fatalf("qasm %v: %v, expected exit %d: %s", args, err, code, out)
		}

		return string(out)
	}

	src, err := os.ReadFile("testdata/bell.qasm")
	if err != nil {
		t.Fatal(err)
	}

	bell := string(src)
	if run(bell, 0, "-lex") == "" || run(bell, 0, "-parse") == "" {
		t.Fatal("missing tokens or parse tree")
	}

	formatted := run(bell, 0, "-format")
	if formatted == "" || run(formatted, 0, "-format") != formatted {
		t.Fatal("unstable formatting")
	}

	run("invalid;", 0, "-validate")
	run("int x=;", 1, "-validate")
	run(bell, 1, "-max-qubits", "1")

	const calls = `def f(int n)->int{return n;} def g(int n)->int{return f(n)+f(n);} qubit q; int i=g(0);`
	if out := run(calls, 1, "-svg", "-svg-max-expansion", "2"); !strings.Contains(out, "pure call expansion exceeds 2") {
		t.Errorf("qasm -svg: got %q, want pure call expansion error", out)
	}

	run(calls, 0, "-svg", "-svg-max-expansion", "3")

	const reshape = `qubit q; array[bit[2],3] a; a[0][0]=measure q; array[bit,3,2] b; b=array[bit,3,2](a);`
	if out := run(reshape, 1, "-svg", "-svg-max-expansion", "2"); !strings.Contains(out, "array expansion exceeds 2") {
		t.Errorf("qasm -svg: got %q, want array expansion error", out)
	}

	run(reshape, 0, "-svg", "-svg-max-expansion", "6")

	const loop = `qubit q; for int i in [1:3] { reset q; }`
	if out := run(loop, 1, "-svg", "-svg-max-expansion", "2"); !strings.Contains(out, "expansion exceeds 2") {
		t.Errorf("qasm -svg-max-expansion 2: got %q, want expansion limit error", out)
	}

	if out := run(loop, 0, "-svg", "-svg-max-expansion", "3"); strings.Count(out, "RESET") != 2 {
		t.Errorf("qasm -svg-max-expansion 3: got %q, want two visible resets after initialization", out)
	}

	run(`qubit q; array[int,3] a={0,1,2}; for int i in a { reset q; break; }`, 0, "-svg", "-svg-max-expansion", "1")

	states := run(bell, 0, "-f", "testdata/bell.qasm")
	if states != run(bell, 0) || !strings.Contains(states, "[00]") || !strings.Contains(states, "[11]") || strings.Count(states, "0.5000") != 2 {
		t.Fatalf("unexpected Bell output: %s", states)
	}

	paths, err := filepath.Glob("testdata/svg/*.qasm")
	if err != nil || len(paths) == 0 {
		t.Fatalf("missing SVG examples: %v", err)
	}

	for _, path := range paths {
		for _, theme := range []string{"cyber", "paper"} {
			out := run("", 0, "-svg", "-theme", theme, "-f", path)

			var doc struct {
				XMLName xml.Name `xml:"svg"`
			}

			if err := xml.Unmarshal([]byte(out), &doc); err != nil {
				t.Errorf("%s %s: %v", path, theme, err)
			}
		}
	}
}
