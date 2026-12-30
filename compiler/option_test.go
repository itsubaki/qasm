package compiler_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/itsubaki/qasm/compiler"
)

func ExampleWithFileIncludes() {
	if _, err := compiler.Compile(
		`include "stdgates.inc"; qubit q; h q;`,
		compiler.WithFileIncludes(false),
	); err != nil {
		panic(err)
	}

	if _, err := compiler.Compile(
		`include "private.inc";`,
		compiler.WithFileIncludes(false),
	); err != nil {
		fmt.Println(errors.Is(err, compiler.ErrIncludeNotAllowed))
	}

	// Output:
	// true
}

func TestWithFileIncludes(t *testing.T) {
	cases := []struct {
		name    string
		text    string
		options []compiler.Option
	}{
		{
			name: "single quoted standard library",
			text: `include 'stdgates.inc'; qubit q; h q;`,
			options: []compiler.Option{
				compiler.WithFileIncludes(false),
			},
		},
		{
			name: "built-in standard library overrides local file",
			text: `include "stdgates.inc"; qubit q; h q;`,
			options: []compiler.Option{
				compiler.WithFileIncludes(false),
			},
		},
		{
			name: "file includes enabled by default",
			text: `include "stdgates.inc"; qubit q; local q;`,
		},
		{
			name: "file includes explicitly enabled",
			text: `include "stdgates.inc"; qubit q; local q;`,
			options: []compiler.Option{
				compiler.WithFileIncludes(true),
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if err := os.WriteFile(
				"stdgates.inc",
				[]byte(`gate local q { U(0, 0, 0) q; }`),
				0600,
			); err != nil {
				t.Fatalf("os.WriteFile: %v", err)
			}

			if _, err := compiler.Compile(c.text, c.options...); err != nil {
				t.Errorf("compiler.Compile: %v", err)
			}
		})
	}
}

func TestWithFileIncludes_disabled(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		absolute bool
		want     error
	}{
		{
			name: "literal backslash in filename",
			text: `include "stdgates\x2einc";`,
			want: compiler.ErrIncludeNotAllowed,
		},
		{
			name: "existing file",
			text: `include "private.inc";`,
			want: compiler.ErrIncludeNotAllowed,
		},
		{
			name: "missing file",
			text: `include "missing.inc";`,
			want: compiler.ErrIncludeNotAllowed,
		},
		{
			name: "relative standard library path",
			text: `include "./stdgates.inc";`,
			want: compiler.ErrIncludeNotAllowed,
		},
		{
			name:     "absolute standard library path",
			absolute: true,
			want:     compiler.ErrIncludeNotAllowed,
		},
		{
			name: "inactive branch",
			text: `if (false) { include "private.inc"; }`,
			want: compiler.ErrIncludeNotAllowed,
		},
		{
			name: "unused function",
			text: `def unused() { include "private.inc"; }`,
			want: compiler.ErrIncludeNotAllowed,
		},
		{
			name: "after end",
			text: `end; include "private.inc";`,
			want: compiler.ErrIncludeNotAllowed,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := []struct {
				name string
				text string
			}{
				{
					name: "stdgates.inc",
					text: `gate local q {}`,
				},
				{
					name: "private.inc",
					text: `gate private q {}`,
				},
			}

			dir := t.TempDir()
			t.Chdir(dir)
			for _, file := range files {
				if err := os.WriteFile(file.name, []byte(file.text), 0600); err != nil {
					t.Fatalf("os.WriteFile: %v", err)
				}
			}

			if c.absolute {
				c.text = fmt.Sprintf(`include %q;`, filepath.Join(dir, "stdgates.inc"))
			}

			circuit, err := compiler.Compile(c.text, compiler.WithFileIncludes(false))
			if !errors.Is(err, c.want) {
				t.Errorf("got=%v, want=%v", err, c.want)
			}

			if circuit != nil {
				t.Error("returned partial circuit")
			}
		})
	}
}
