package scan

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"strings"
)

// NewScanner scans source lines without the default 64 KiB token limit.
// Its buffer grows on demand.
func NewScanner(r io.Reader) *bufio.Scanner {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(nil, math.MaxInt)
	return scanner
}

func Text(r io.Reader) (string, error) {
	scanner := NewScanner(r)

	var text strings.Builder
	for scanner.Scan() {
		text.WriteString(scanner.Text())
		text.WriteByte('\n')
	}

	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("scan: %w", err)
	}

	return text.String(), nil
}

func MustText(r io.Reader) string {
	return Must(Text(r))
}

func Must(s string, err error) string {
	if err != nil {
		panic(err)
	}

	return s
}
