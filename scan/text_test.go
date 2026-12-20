package scan_test

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/scan"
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
	cases := []struct {
		name  string
		input string
		want  string
	}{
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
	}

	for _, c := range cases {
		got, err := scan.Text(strings.NewReader(c.input))
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		if got != c.want {
			t.Errorf("%s: got=%q, want=%q", c.name, got, c.want)
		}
	}
}

func TestText_invalid(t *testing.T) {
	cases := []struct {
		name   string
		reader io.Reader
		want   error
	}{
		{
			name:   "readFailure",
			reader: &errorReader{},
			want:   errRead,
		},
	}

	for _, c := range cases {
		if _, err := scan.Text(c.reader); !errors.Is(err, c.want) {
			t.Errorf("%s: got=%v, want=%v", c.name, err, c.want)
		}
	}
}

func TestMustText(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "appendNewline",
			input: "const int a = 42;",
			want:  "const int a = 42;\n",
		},
	}

	for _, c := range cases {
		if got := scan.MustText(strings.NewReader(c.input)); got != c.want {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
		}
	}
}

func TestMust_invalid(t *testing.T) {
	cases := []struct {
		name string
		text string
		err  error
	}{
		{
			name: "panicOnError",
			text: "",
			err:  errRead,
		},
	}

	for _, c := range cases {
		var got any
		func() {
			defer func() {
				got = recover()
			}()

			scan.Must(c.text, c.err)
		}()

		if got != c.err {
			t.Errorf("%s: panic=%v, want=%v", c.name, got, c.err)
		}
	}
}

var errRead = errors.New("something went wrong")

type errorReader struct{}

func (e *errorReader) Read(p []byte) (n int, err error) {
	return 0, errRead
}
