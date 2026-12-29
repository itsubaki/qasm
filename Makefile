SHELL := /bin/bash

test:
	go test -v -cover $(shell go list ./... | grep -v /cmd | grep -v /gen | grep -v -E "qasm$$") -v -coverprofile=coverage.txt -covermode=atomic
	go tool cover -html=coverage.txt -o coverage.html

.PHONY: doc
doc:
	go doc -http

lint:
	golangci-lint run

cov:
	go install github.com/itsubaki/gocov@latest
	gocov
	open coverage.html

update:
	GOPROXY=direct go get github.com/itsubaki/q@HEAD
	go get -u ./...
	go mod tidy
	pinact run -u

antlr:
	cd grammar && curl -s -O https://raw.githubusercontent.com/openqasm/openqasm/refs/heads/main/source/grammar/qasm3Lexer.g4
	cd grammar && curl -s -O https://raw.githubusercontent.com/openqasm/openqasm/refs/heads/main/source/grammar/qasm3Parser.g4
	pip install antlr4-tools
	cd grammar && antlr4 -Dlanguage=Go -visitor -o ../gen/parser -package parser qasm3Lexer.g4 qasm3Parser.g4

shor:
	cat testdata/shor15.qasm | go run main.go -top 8

grover:
	cat testdata/grover.qasm | go run main.go -top 8

counting:
	cat testdata/quantum_counting.qasm | go run main.go -top 16

lex:
	cat testdata/bell.qasm | go run main.go -lex

parse:
	cat testdata/bell.qasm | go run main.go -parse

format:
	cat testdata/bell.qasm | go run main.go -format

validate:
	cat testdata/qft.qasm | go run main.go -validate

.PHONY: svg
svg:
	go run main.go -svg --theme cyber < testdata/svg/barrier.qasm               > testdata/svg/barrier.svg
	go run main.go -svg --theme cyber < testdata/svg/bell.qasm                  > testdata/svg/bell.svg
	go run main.go -svg --theme cyber < testdata/svg/broadcast.qasm             > testdata/svg/broadcast.svg
	go run main.go -svg --theme cyber < testdata/svg/gate_arguments.qasm        > testdata/svg/gate_arguments.svg
	go run main.go -svg --theme cyber < testdata/svg/ghz.qasm                   > testdata/svg/ghz.svg
	go run main.go -svg --theme cyber < testdata/svg/gphase.qasm                > testdata/svg/gphase.svg
	go run main.go -svg --theme cyber < testdata/svg/grover.qasm                > testdata/svg/grover.svg
	go run main.go -svg --theme cyber < testdata/svg/inv_qft.qasm               > testdata/svg/inv_qft.svg
	go run main.go -svg --theme cyber < testdata/svg/long_wire_labels.qasm      > testdata/svg/long_wire_labels.svg
	go run main.go -svg --theme cyber < testdata/svg/measurement.qasm           > testdata/svg/measurement.svg
	go run main.go -svg --theme cyber < testdata/svg/name_case.qasm             > testdata/svg/name_case.svg
	go run main.go -svg --theme cyber < testdata/svg/negctrl.qasm               > testdata/svg/negctrl.svg
	go run main.go -svg --theme cyber < testdata/svg/quantum_teleportation.qasm > testdata/svg/quantum_teleportation.svg
	go run main.go -svg --theme cyber < testdata/svg/shor15.qasm                > testdata/svg/shor15.svg
	go run main.go -svg --theme cyber < testdata/svg/subroutine_parameters.qasm > testdata/svg/subroutine_parameters.svg
	go run main.go -svg --theme cyber < testdata/svg/subroutine_wires.qasm      > testdata/svg/subroutine_wires.svg
	go run main.go -svg --theme cyber < testdata/svg/swap_pairs.qasm            > testdata/svg/swap_pairs.svg

.PHONY: qa
qa:
	go test -count=1 ./...
	go vet $$(go list ./... | grep -v '/gen/parser$$')
	go vet -unreachable=false ./gen/parser
	go test ./tools/qa -run='^$$' -fuzz='^FuzzProgram$$' -fuzztime=3000x -parallel=2
	go test ./executor -run='^$$' -fuzz='^FuzzPow$$' -fuzztime=3000x -parallel=2
