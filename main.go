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
	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/parser"
	"github.com/itsubaki/qasm/scan"
	renderer "github.com/itsubaki/qasm/svg"
)

func main() {
	var filepath string
	var top, maxQubits int
	var repl, lex, parse, validate, svg, verbose bool
	var theme string
	flag.StringVar(&filepath, "f", "", "filepath")
	flag.IntVar(&top, "top", -1, "top results")
	flag.IntVar(&maxQubits, "max-qubits", 0, "Maximum number of qubits (0 or less for unlimited)")
	flag.BoolVar(&repl, "repl", false, "REPL(read-eval-print loop) mode")
	flag.BoolVar(&lex, "lex", false, "Lex the input into a sequence of tokens")
	flag.BoolVar(&parse, "parse", false, "Parse the input and convert it into an AST (abstract syntax tree)")
	flag.BoolVar(&validate, "validate", false, "Validate the input without executing it")
	flag.BoolVar(&svg, "svg", false, "Render the circuit as an SVG")
	flag.BoolVar(&verbose, "verbose", false, "Enable verbose output")
	flag.StringVar(&theme, "theme", "paper", "SVG theme (paper/cyber)")
	flag.Parse()

	switch {
	case lex:
		text, err := Read(filepath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		for _, token := range parser.Lex(text) {
			fmt.Println(token)
		}
	case parse:
		text, err := Read(filepath)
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
	case validate:
		text, err := Read(filepath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		if _, err := parser.Parse(text); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case svg:
		text, err := Read(filepath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		config := renderer.DefaultConfig
		switch strings.ToLower(theme) {
		case "paper":
			config.Theme = renderer.Paper
		case "cyber":
			config.Theme = renderer.Cyber
		}

		diagram, err := renderer.SVG(text, config)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		fmt.Println(diagram)
	case repl:
		REPL(executor.WithMaxQubits(maxQubits))
	default:
		circuit, err := func() (*ir.Circuit, error) {
			if filepath != "" {
				return compiler.CompileFile(filepath)
			}

			text, err := Read("")
			if err != nil {
				return nil, err
			}

			return compiler.Compile(text)
		}()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		result, err := executor.Execute(circuit, executor.WithMaxQubits(maxQubits))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		print(os.Stdout, result, top)
		if verbose {
			printEnviron(os.Stdout, result, circuit.Ops)
		}
	}
}

func Read(filepath string) (string, error) {
	if filepath != "" {
		read, err := os.ReadFile(filepath)
		if err != nil {
			return "", fmt.Errorf("read file %s: %w", filepath, err)
		}

		return string(read), nil
	}

	text, err := scan.Text(os.Stdin)
	if err != nil {
		return "", fmt.Errorf("read stdin: %w", err)
	}

	return text, nil
}

// REPL runs an interactive compiler/executor session.
func REPL(opts ...executor.Option) {
	sigint := make(chan os.Signal, 2)
	signal.Notify(sigint, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigint)

	repl(os.Stdin, os.Stdout, sigint, opts...)
}

func repl(in io.Reader, out io.Writer, signals <-chan os.Signal, opts ...executor.Option) {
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
	session := executor.NewSession(opts...)

	_, _ = fmt.Fprintln(out, "qasm> OPENQASM 3.0;")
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
				compiled = compiler.Session{}
				ops = nil
				session = executor.NewSession(opts...)
				continue
			case ":print", ":p":
				result := session.Result()
				_, _ = fmt.Fprintln(out, "--- STATE ---")
				print(out, result, -1)
				_, _ = fmt.Fprintln(out, "--- ENVIRONMENT ---")
				printEnviron(out, result, ops)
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

	for _, state := range q.Top(result.Q.Qubit().State(result.Index()...), top) {
		_, _ = fmt.Fprintln(out, state)
	}
}

func printEnviron(out io.Writer, result *executor.Result, ops []ir.Op) {
	constants := make(map[string]any)
	variables := maps.Clone(result.Variables)
	bits, bitArrays := make(map[string]bool), make(map[string][]bool)
	qubits, qubitArrays := make(map[string]q.Qubit), make(map[string][]q.Qubit)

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

			if value, ok := result.Qubits[op.Name]; ok {
				if op.Type.Size == nil && len(value) == 1 {
					qubits[op.Name] = value[0]
				} else {
					qubitArrays[op.Name] = value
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
