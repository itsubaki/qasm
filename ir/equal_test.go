package ir_test

import (
	"fmt"
	"testing"

	"github.com/itsubaki/qasm/ir"
)

func ExampleEqual() {
	a := &ir.Circuit{
		Ops: []ir.Op{
			&ir.Gate{
				Name: "x",
			},
		},
	}

	b := &ir.Circuit{
		Ops: []ir.Op{
			&ir.Gate{
				Name: "x",
			},
		},
	}

	fmt.Println(ir.Equal(a, b))
	b.Ops[0].(*ir.Gate).Name = "h"
	fmt.Println(ir.Equal(a, b))

	// Output:
	// true
	// false
}

func TestEqual(t *testing.T) {
	cases := []struct {
		name string
		a    *ir.Circuit
		b    *ir.Circuit
		want bool
	}{
		{
			name: "bothNil",
			want: true,
		},
		{
			name: "nilAndEmpty",
			b:    &ir.Circuit{},
		},
		{
			name: "empty",
			a:    &ir.Circuit{},
			b:    &ir.Circuit{},
			want: true,
		},
		{
			name: "version",
			a: &ir.Circuit{
				Version: "3.0",
			},
			b: &ir.Circuit{
				Version: "3.1",
			},
		},
		{
			name: "independentWireIndices",
			a: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name:  "q",
						Index: new(1),
					},
				},
			},
			b: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name:  "q",
						Index: new(1),
					},
				},
			},
			want: true,
		},
		{
			name: "wireMetadata",
			a: &ir.Circuit{
				Clbits: []ir.Wire{
					{
						Name: "a",
					},
				},
			},
			b: &ir.Circuit{
				Clbits: []ir.Wire{
					{
						Name: "b",
					},
				},
			},
		},
		{
			name: "nilAndEmptyOperations",
			a:    &ir.Circuit{},
			b: &ir.Circuit{
				Ops: []ir.Op{},
			},
		},
		{
			name: "primitiveAndEmptyComposite",
			a: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Gate{
						Name: "x",
					},
				},
			},
			b: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Gate{
						Name: "x",
						Body: []ir.Op{},
					},
				},
			},
		},
		{
			name: "operationOrder",
			a: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Gate{
						Name: "x",
					},
					&ir.Gate{
						Name: "h",
					},
				},
			},
			b: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Gate{
						Name: "h",
					},
					&ir.Gate{
						Name: "x",
					},
				},
			},
		},
		{
			name: "exactParameters",
			a: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Gate{
						Name:   "rx",
						Params: []float64{1},
					},
				},
			},
			b: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Gate{
						Name:   "rx",
						Params: []float64{1 + 1e-12},
					},
				},
			},
		},
		{
			name: "literalTypes",
			a: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Return{
						Value: &ir.Literal{
							Value: int64(1),
						},
					},
				},
			},
			b: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Return{
						Value: &ir.Literal{
							Value: float64(1),
						},
					},
				},
			},
		},
	}

	for _, c := range cases {
		if got := ir.Equal(c.a, c.b); got != c.want {
			t.Errorf("%s: Equal(a, b) = %v, want %v", c.name, got, c.want)
		}

		if got := ir.Equal(c.b, c.a); got != c.want {
			t.Errorf("%s: Equal(b, a) = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestEqual_nested(t *testing.T) {
	cases := []struct {
		name string
		a    *ir.Circuit
		b    *ir.Circuit
		want bool
	}{
		{
			name: "sharedAndIndependentNodes",
			a: func() *ir.Circuit {
				node := &ir.Block{
					Body: []ir.Op{
						&ir.Return{
							Value: &ir.Literal{
								Value: int64(1),
							},
						},
					},
				}
				return &ir.Circuit{
					Ops: []ir.Op{node, node},
				}
			}(),
			b: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Block{
						Body: []ir.Op{
							&ir.Return{
								Value: &ir.Literal{
									Value: int64(1),
								},
							},
						},
					},
					&ir.Block{
						Body: []ir.Op{
							&ir.Return{
								Value: &ir.Literal{
									Value: int64(1),
								},
							},
						},
					},
				},
			},
			want: true,
		},
		{
			name: "differentLiteral",
			a: func() *ir.Circuit {
				node := &ir.Block{
					Body: []ir.Op{
						&ir.Return{
							Value: &ir.Literal{
								Value: int64(1),
							},
						},
					},
				}
				return &ir.Circuit{
					Ops: []ir.Op{node, node},
				}
			}(),
			b: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Block{
						Body: []ir.Op{
							&ir.Return{
								Value: &ir.Literal{
									Value: int64(2),
								},
							},
						},
					},
					&ir.Block{
						Body: []ir.Op{
							&ir.Return{
								Value: &ir.Literal{
									Value: int64(1),
								},
							},
						},
					},
				},
			},
			want: false,
		},
	}

	for _, c := range cases {
		if got := ir.Equal(c.a, c.b); got != c.want {
			t.Errorf("%s: Equal(a, b) = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestEqual_cycles(t *testing.T) {
	cases := []struct {
		name string
		a    *ir.Circuit
		b    *ir.Circuit
		want bool
	}{
		{
			name: "matching",
			a: func() *ir.Circuit {
				node := &ir.Block{}
				node.Body = []ir.Op{
					node,
					&ir.Break{},
				}
				return &ir.Circuit{
					Ops: []ir.Op{node},
				}
			}(),
			b: func() *ir.Circuit {
				node := &ir.Block{}
				node.Body = []ir.Op{
					node,
					&ir.Break{},
				}
				return &ir.Circuit{
					Ops: []ir.Op{node},
				}
			}(),
			want: true,
		},
		{
			name: "differentContents",
			a: func() *ir.Circuit {
				node := &ir.Block{}
				node.Body = []ir.Op{
					node,
					&ir.Break{},
				}
				return &ir.Circuit{
					Ops: []ir.Op{node},
				}
			}(),
			b: func() *ir.Circuit {
				node := &ir.Block{}
				node.Body = []ir.Op{
					node,
					&ir.Continue{},
				}
				return &ir.Circuit{
					Ops: []ir.Op{node},
				}
			}(),
			want: false,
		},
	}

	for _, c := range cases {
		if got := ir.Equal(c.a, c.b); got != c.want {
			t.Errorf("%s: Equal(a, b) = %v, want %v", c.name, got, c.want)
		}
	}
}
