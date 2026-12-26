package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/itsubaki/q"
	"github.com/itsubaki/q/math/epsilon"
	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/emitter"
	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/formatter"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/lowering"
	"github.com/itsubaki/qasm/optimizer"
	"github.com/itsubaki/qasm/parser"
	"github.com/itsubaki/qasm/scan"
	renderer "github.com/itsubaki/qasm/svg"
	"github.com/itsubaki/qasm/transpiler"
)

func main() {
	var filepath string
	var top, maxQubits int
	var repl, lex, parse, format, validate, svg, verbose, includeStdgates bool
	var optimize, lower, emit bool
	var theme string
	flag.StringVar(&filepath, "f", "", "filepath")
	flag.IntVar(&top, "top", -1, "top results")
	flag.IntVar(&maxQubits, "max-qubits", 0, "Maximum number of qubits (0 or less for unlimited)")
	flag.BoolVar(&includeStdgates, "include-stdgates", false, "Automatically include stdgates.inc in REPL mode")
	flag.BoolVar(&repl, "repl", false, "REPL(read-eval-print loop) mode")
	flag.BoolVar(&lex, "lex", false, "Lex the input into a sequence of tokens")
	flag.BoolVar(&parse, "parse", false, "Parse the input and convert it into an AST (abstract syntax tree)")
	flag.BoolVar(&format, "format", false, "Format the input as OpenQASM source")
	flag.BoolVar(&validate, "validate", false, "Validate the input without executing it")
	flag.BoolVar(&svg, "svg", false, "Render the circuit as an SVG")
	flag.BoolVar(&optimize, "optimize", false, "Optimize the circuit before execution or emission")
	flag.BoolVar(&lower, "lower", false, "Resolve the circuit statically before execution or emission")
	flag.BoolVar(&emit, "emit", false, "Write the transformed circuit as OpenQASM instead of executing it")
	flag.BoolVar(&verbose, "verbose", false, "Enable verbose output")
	flag.StringVar(&theme, "theme", "paper", "SVG theme (paper/cyber)")
	flag.Parse()

	switch {
	case lex:
		text, err := read(filepath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		for _, token := range parser.Lex(text) {
			fmt.Println(token)
		}
	case parse:
		text, err := read(filepath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		tree, err := parser.StringTree(text)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		fmt.Println(tree)
	case format:
		text, err := read(filepath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		formatted, err := formatter.Format(text)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		fmt.Print(formatted)
	case validate:
		text, err := read(filepath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		if _, err := parser.Parse(text); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case svg:
		circuit, err := compile(filepath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		config := renderer.DefaultConfig
		config.Theme = renderer.Switch(strings.ToLower(theme))
		diagram, err := renderer.SVG(circuit, config)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		fmt.Println(diagram)
	case repl:
		REPL(includeStdgates, executor.WithMaxQubits(maxQubits))
	default:
		circuit, err := compile(filepath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		circuit, err = transpile(circuit, optimize, lower)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		if emit {
			source, err := emitter.Emit(circuit)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}

			fmt.Print(source)
			return
		}

		result, err := executor.Execute(circuit, executor.WithMaxQubits(maxQubits))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		print(os.Stdout, result, top)
		if verbose {
			Verbose(os.Stdout, result, circuit.Ops)
		}
	}
}

func compile(filepath string) (*ir.Circuit, error) {
	if filepath != "" {
		return compiler.CompileFile(filepath)
	}

	text, err := readStdin()
	if err != nil {
		return nil, err
	}

	return compiler.Compile(text)
}

func transpile(circuit *ir.Circuit, optimize, lower bool) (*ir.Circuit, error) {
	var passes []transpiler.Pass
	if optimize {
		passes = append(passes, optimizer.Optimize)
	}

	if lower {
		passes = append(passes, loweringPass())
	}

	if optimize && lower {
		passes = append(passes, optimizer.Optimize)
	}

	return transpiler.Transpile(circuit, passes...)
}

func loweringPass(options ...lowering.Option) transpiler.Pass {
	return func(circuit *ir.Circuit) (*ir.Circuit, error) {
		return lowering.Lower(circuit, options...)
	}
}

func read(filepath string) (string, error) {
	if filepath != "" {
		read, err := os.ReadFile(filepath)
		if err != nil {
			return "", fmt.Errorf("read file %s: %w", filepath, err)
		}

		return string(read), nil
	}

	return readStdin()
}

func readStdin() (string, error) {
	text, err := scan.Text(os.Stdin)
	if err != nil {
		return "", fmt.Errorf("read stdin: %w", err)
	}

	return text, nil
}

// REPL runs an interactive compiler/executor session.
func REPL(includeStdgates bool, opts ...executor.Option) {
	sigint := make(chan os.Signal, 2)
	signal.Notify(sigint, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigint)

	repl(os.Stdin, os.Stdout, sigint, includeStdgates, opts...)
}

func repl(in io.Reader, out io.Writer, signals <-chan os.Signal, includeStdgates bool, opts ...executor.Option) {
	type line struct {
		text string
		err  error
	}

	input := make(chan line)
	done := make(chan struct{})
	defer close(done)

	go func() {
		defer close(input)

		s := bufio.NewScanner(in)
		for s.Scan() {
			select {
			case input <- line{text: s.Text()}:
			case <-done:
				return
			}
		}

		if err := s.Err(); err != nil {
			select {
			case input <- line{err: err}:
			case <-done:
			}
		}
	}()

	var compiled compiler.Session
	var ops []ir.Op
	var session *executor.Session

	// Initialize the compiler and executor sessions
	startup := "OPENQASM 3.0;"
	if includeStdgates {
		startup += "\ninclude \"stdgates.inc\";"
	}

	reset := func() error {
		compiled = compiler.Session{}
		session = executor.NewSession(opts...)
		circuit, err := compiled.Compile(startup)
		if err != nil {
			return err
		}

		if _, err := session.Execute(circuit); err != nil {
			return err
		}

		ops = circuit.Ops
		return nil
	}

	if err := reset(); err != nil {
		_, _ = fmt.Fprintln(out, err)
		return
	}

	// Print the initial REPL prompt and startup statements
	_, _ = fmt.Fprintln(out, "qasm> OPENQASM 3.0;")
	if includeStdgates {
		_, _ = fmt.Fprintln(out, "qasm> include \"stdgates.inc\";")
	}

	for {
		_, _ = fmt.Fprint(out, "qasm> ")
		select {
		case <-signals:
			return
		case line, ok := <-input:
			if !ok {
				return
			}

			if line.err != nil {
				_, _ = fmt.Fprintln(out, fmt.Errorf("read stdin: %w", line.err))
				return
			}

			text := line.text
			if strings.TrimSpace(text) == "" {
				continue
			}

			switch text {
			case ":exit", ":quit", ":q":
				return
			case ":reset", ":r":
				if err := reset(); err != nil {
					_, _ = fmt.Fprintln(out, err)
					return
				}
				continue
			case ":print", ":p":
				result := session.Result()
				_, _ = fmt.Fprintln(out, "--- STATE ---")
				print(out, result, -1)
				_, _ = fmt.Fprintln(out, "--- ENVIRONMENT ---")
				Verbose(out, result, ops)
				continue
			}

			next := compiled
			circuit, err := next.Compile(text)
			if err != nil {
				_, _ = fmt.Fprintln(out, err)
				continue
			}

			result, err := session.Execute(circuit)
			if err != nil {
				_, _ = fmt.Fprintln(out, err)
				continue
			}

			next.Retain(result.Names)
			compiled = next
			for _, op := range circuit.Ops {
				var name string
				switch op := op.(type) {
				case *ir.Declaration:
					name = op.Name
				case *ir.GateDefinition:
					name = op.Name
				case *ir.FunctionDefinition:
					name = op.Name
				}

				if slices.Contains(result.Names, name) {
					ops = append(ops, op)
				}
			}
		}
	}
}

func print(out io.Writer, result *executor.Result, top int) {
	if result.Q.NumQubits() == 0 {
		return
	}

	states := result.Q.Qubit().State(result.Index()...)
	for _, state := range q.Top(q.Trunc(states, epsilon.AbsTol*epsilon.AbsTol), top) {
		_, _ = fmt.Fprintln(out, state)
	}
}

func Verbose(out io.Writer, result *executor.Result, ops []ir.Op) {
	constants := make(map[string]any)
	variables := maps.Clone(result.Variables)
	bits, bitArrays := make(map[string]bool), make(map[string][]bool)
	qubits, qubitArrays := make(map[string]q.Qubit), make(map[string][]q.Qubit)

	for name, value := range result.Qubits {
		if slices.Contains(result.QubitArrays, name) || len(value) != 1 {
			qubitArrays[name] = value
			continue
		}

		qubits[name] = value[0]
	}

	var gates, subroutines []string
	for _, op := range ops {
		switch op := op.(type) {
		case *ir.Declaration:
			if value, ok := result.Variables[op.Name]; ok && op.Constant {
				constants[op.Name] = value
				delete(variables, op.Name)
			}

			if value, ok := result.Clbits[op.Name]; ok {
				if op.Type.Size == nil && len(value) == 1 {
					bits[op.Name] = value[0]
				} else {
					bitArrays[op.Name] = value
				}
			}
		case *ir.GateDefinition:
			if slices.Contains(result.Names, op.Name) {
				gates = append(gates, op.Name)
			}
		case *ir.FunctionDefinition:
			if slices.Contains(result.Names, op.Name) {
				subroutines = append(subroutines, op.Name)
			}
		}
	}

	slices.Sort(gates)
	slices.Sort(subroutines)
	_, _ = fmt.Fprintf(out, "%-10s: %v\n", "const", constants)
	_, _ = fmt.Fprintf(out, "%-10s: %v\n", "variable", variables)
	_, _ = fmt.Fprintf(out, "%-10s: %v\n", "bit", bits)
	_, _ = fmt.Fprintf(out, "%-10s: %v\n", "bit[]", bitArrays)
	_, _ = fmt.Fprintf(out, "%-10s: %v\n", "qubit", qubits)
	_, _ = fmt.Fprintf(out, "%-10s: %v\n", "qubit[]", qubitArrays)
	_, _ = fmt.Fprintf(out, "%-10s: %v\n", "gate", gates)
	_, _ = fmt.Fprintf(out, "%-10s: %v\n", "subroutine", subroutines)
	if len(result.HardwareQubits) > 0 {
		_, _ = fmt.Fprintf(out, "%-10s: %v\n", "hardware", result.HardwareQubits)
	}
}
