package ir

import "reflect"

// Equal reports whether a and b have deeply equal IR contents, including wire
// metadata and operation order. It uses reflect.DeepEqual: numeric values are
// compared exactly, and nil and empty slices are distinct. In particular, a
// primitive gate's nil Body differs from an empty composite Body.
// Equal compares structure, not execution results, and does not validate inputs.
func Equal(a, b *Circuit) bool {
	return reflect.DeepEqual(a, b)
}
