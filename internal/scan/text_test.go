package scan_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/itsubaki/qasm/internal/scan"
)

func ExampleText() {
	text, err := scan.Text(strings.NewReader("const int a = 42;"))
	if err != nil {
		panic(err)
	}

	fmt.Print(text)

	// Output:
	// const int a = 42;
}

func TestText(t *testing.T) {
	longLine := "//" + strings.Repeat("a", 66000)

	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "longLine",
			input: longLine + "\r\nqubit q;",
			want:  longLine + "\nqubit q;\n",
		},
		{
			name:  "appendNewline",
			input: "const int a = 42;",
			want:  "const int a = 42;\n",
		},
		{
			name:  "emptyInput",
			input: "",
			want:  "",
		},
		{
			name:  "normalizeLineEndings",
			input: "a\r\n\nb\n",
			want:  "a\n\nb\n",
		},
	}

	for _, c := range cases {
		got, err := scan.Text(strings.NewReader(c.input))
		if err != nil {
			t.Errorf("%s: Text(%d bytes): %v", c.name, len(c.input), err)
			continue
		}

		if got != c.want {
			t.Errorf("%s: Text(%q) = %q, want %q", c.name, c.input, got, c.want)
		}
	}
}

func TestText_readError(t *testing.T) {
	want := errors.New("read failed")

	got, err := scan.Text(iotest.ErrReader(want))
	if !errors.Is(err, want) {
		t.Errorf("Text error = %v, want %v", err, want)
	}

	if got != "" {
		t.Errorf("Text returned %q on read failure, want empty string", got)
	}
}

func TestMustText(t *testing.T) {
	const input = "const int a = 42;"
	const want = "const int a = 42;\n"

	if got := scan.MustText(strings.NewReader(input)); got != want {
		t.Errorf("MustText(%q) = %q, want %q", input, got, want)
	}
}

func TestMust_panicOnError(t *testing.T) {
	want := errors.New("read failed")
	defer func() {
		got := recover()
		if err, ok := got.(error); !ok || !errors.Is(err, want) {
			t.Errorf("Must panic = %v, want %v", got, want)
		}
	}()

	scan.Must("", want)
}
