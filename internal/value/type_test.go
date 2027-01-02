package value_test

import (
	"testing"

	"github.com/itsubaki/qasm/internal/value"
)

func TestCheckArrayCast(t *testing.T) {
	bit := value.Type{
		Kind:  "bit",
		Width: value.Unsized,
	}
	register := value.Type{
		Kind:  "bit",
		Width: 3,
	}
	integer := value.Type{
		Kind:  "uint",
		Width: 3,
	}

	unsized := value.Type{
		Kind:  "int",
		Width: value.Unsized,
	}

	cases := []struct {
		name    string
		src     value.Type
		from    int
		dst     value.Type
		to      int
		wantErr bool
	}{
		{
			name:    "elementConversion",
			src:     register,
			from:    1,
			dst:     integer,
			to:      1,
			wantErr: false,
		},
		{
			name:    "registerToUnsizedInteger",
			src:     register,
			from:    1,
			dst:     unsized,
			to:      1,
			wantErr: true,
		},
		{
			name:    "unsizedIntegerToRegister",
			src:     unsized,
			from:    1,
			dst:     register,
			to:      1,
			wantErr: true,
		},
		{
			name:    "packBitRow",
			src:     bit,
			from:    2,
			dst:     register,
			to:      1,
			wantErr: false,
		},
		{
			name:    "unpackRegister",
			src:     register,
			from:    1,
			dst:     bit,
			to:      2,
			wantErr: false,
		},
		{
			name:    "dropTwoAxes",
			src:     bit,
			from:    3,
			dst:     register,
			to:      1,
			wantErr: true,
		},
		{
			name:    "packIntoInteger",
			src:     bit,
			from:    2,
			dst:     integer,
			to:      1,
			wantErr: true,
		},
	}

	for _, c := range cases {
		err := value.CheckArrayCast(c.src, c.from, c.dst, c.to)
		if (err != nil) != c.wantErr {
			t.Errorf("%s: CheckArrayCast(%v, %d, %v, %d) error = %v, wantErr=%v", c.name, c.src, c.from, c.dst, c.to, err, c.wantErr)
		}
	}
}

func TestBinaryType(t *testing.T) {
	integer := value.Type{
		Kind:  "int",
		Width: value.Unsized,
	}
	angle := value.Type{
		Kind:  "angle",
		Width: 3,
	}
	power := value.Type{
		Kind:     "int",
		Width:    value.Unsized,
		MayFloat: true,
	}
	product := value.Type{
		Kind:     "angle",
		Width:    3,
		MayFloat: true,
	}

	cases := []struct {
		name string
		op   string
		lhs  value.Type
		rhs  value.Type
		want value.Type
	}{
		{
			name: "shiftByExplicitWidth",
			op:   "<<",
			lhs: value.Type{
				Kind:  "uint",
				Width: 8,
			},
			rhs: value.Type{
				Kind:         "uint",
				Width:        value.Unsized,
				DynamicWidth: true,
			},
			want: value.Type{
				Kind:  "uint",
				Width: 8,
			},
		},
		{
			name: "scalarLessThanVector",
			op:   "<",
			lhs: value.Type{
				Kind:  "bit",
				Width: value.Unsized,
			},
			rhs: value.Type{
				Kind:  "bit",
				Width: 1,
			},
			want: value.Type{
				Kind:  "bool",
				Width: value.Unsized,
			},
		},
		{
			name: "vectorGreaterThanScalar",
			op:   ">=",
			lhs: value.Type{
				Kind:         "bit",
				DynamicWidth: true,
			},
			rhs: value.Type{
				Kind:  "bit",
				Width: value.Unsized,
			},
			want: value.Type{
				Kind:  "bool",
				Width: value.Unsized,
			},
		},
		{
			name: "signedExponent",
			op:   "**",
			lhs:  integer,
			rhs:  integer,
			want: power,
		},
		{
			name: "angleOrFloat",
			op:   "*",
			lhs:  power,
			rhs:  angle,
			want: product,
		},
		{
			name: "quotientOrFloat",
			op:   "/",
			lhs:  product,
			rhs:  angle,
			want: value.Type{
				Kind:     "uint",
				Width:    3,
				MayFloat: true,
			},
		},
		{
			name: "shiftRequiresInteger",
			op:   "<<",
			lhs:  power,
			rhs: value.Type{
				Kind:  "uint",
				Width: 2,
			},
			want: value.Type{
				Kind:  "int",
				Width: 64,
			},
		},
	}

	for _, c := range cases {
		got, err := value.BinaryType(c.op, value.Operand{Type: c.lhs}, value.Operand{Type: c.rhs})
		if err != nil || got != c.want {
			t.Errorf("%s: BinaryType(%q, %+v, %+v)=(%+v, %v), want %+v", c.name, c.op, c.lhs, c.rhs, got, err, c.want)
		}
	}
}

func TestBinaryType_unsupportedOperator(t *testing.T) {
	operand := value.Operand{
		Type: value.Type{
			Kind:  "int",
			Width: value.Unsized,
		},
	}

	if got, err := value.BinaryType("unknown", operand, operand); err == nil {
		t.Errorf("BinaryType(unknown, int, int)=%v, want error", got)
	}
}

func TestType_MatchesElement(t *testing.T) {
	unsized := value.Type{
		Kind:  "int",
		Width: value.Unsized,
	}
	sized := value.Type{
		Kind:  "int",
		Width: 8,
	}
	dynamic := value.Type{
		Kind:         "int",
		Width:        value.Unsized,
		DynamicWidth: true,
	}

	cases := []struct {
		left  value.Type
		right value.Type
		want  bool
	}{
		{
			left:  unsized,
			right: unsized,
			want:  true,
		},
		{
			left:  sized,
			right: sized,
			want:  true,
		},
		{
			left:  sized,
			right: dynamic,
			want:  true,
		},
		{
			left:  unsized,
			right: dynamic,
			want:  false,
		},
		{
			left:  unsized,
			right: sized,
			want:  false,
		},
		{
			left: sized,
			right: value.Type{
				Kind:  "int",
				Width: 16,
			},
			want: false,
		},
		{
			left: dynamic,
			right: value.Type{
				Kind:  "uint",
				Width: 8,
			},
			want: false,
		},
	}

	for _, c := range cases {
		if got := c.left.MatchesElement(c.right); got != c.want {
			t.Errorf("%+v.MatchesElement(%+v) = %v, want %v", c.left, c.right, got, c.want)
		}

		if got := c.right.MatchesElement(c.left); got != c.want {
			t.Errorf("%+v.MatchesElement(%+v) = %v, want %v", c.right, c.left, got, c.want)
		}
	}
}

func TestType_IntegerWidth(t *testing.T) {
	cases := []struct {
		name string
		typ  value.Type
		want int
	}{
		{
			name: "explicit",
			typ: value.Type{
				Kind:  "uint",
				Width: 3,
			},
			want: 3,
		},
		{
			name: "omitted",
			typ: value.Type{
				Kind:  "int",
				Width: value.Unsized,
			},
			want: 64,
		},
		{
			name: "dynamic",
			typ: value.Type{
				Kind:         "uint",
				Width:        value.Unsized,
				DynamicWidth: true,
			},
			want: value.Unsized,
		},
		{
			name: "possibleFloat",
			typ: value.Type{
				Kind:     "int",
				Width:    3,
				MayFloat: true,
			},
			want: value.Unsized,
		},
		{
			name: "angle",
			typ: value.Type{
				Kind:  "angle",
				Width: 3,
			},
			want: value.Unsized,
		},
	}

	for _, c := range cases {
		if got := c.typ.IntegerWidth(); got != c.want {
			t.Errorf("%s: IntegerWidth(%+v)=%d, want %d", c.name, c.typ, got, c.want)
		}
	}
}

func TestType_BitWidths(t *testing.T) {
	integer := value.Type{
		Kind:  "int",
		Width: value.Unsized,
	}
	vector := value.Type{
		Kind:  "bit",
		Width: 3,
	}
	scalar := value.Type{
		Kind:  "bit",
		Width: value.Unsized,
	}
	dynamic := value.Type{
		Kind:         "bit",
		Width:        value.Unsized,
		DynamicWidth: true,
	}

	cases := []struct {
		name             string
		src, dst         value.Type
		wantFrom, wantTo int
	}{
		{
			name:     "vectorToInteger",
			src:      vector,
			dst:      integer,
			wantFrom: 3,
			wantTo:   64,
		},
		{
			name:     "scalarToInteger",
			src:      scalar,
			dst:      integer,
			wantFrom: 1,
			wantTo:   64,
		},
		{
			name:     "integerToVector",
			src:      integer,
			dst:      vector,
			wantFrom: 64,
			wantTo:   3,
		},
		{
			name:     "truthConversion",
			src:      integer,
			dst:      scalar,
			wantFrom: value.Unsized,
			wantTo:   value.Unsized,
		},
		{
			name:     "runtimeVector",
			src:      dynamic,
			dst:      integer,
			wantFrom: value.Unsized,
			wantTo:   value.Unsized,
		},
	}

	for _, c := range cases {
		from, to := c.src.BitWidths(c.dst)
		if from != c.wantFrom || to != c.wantTo {
			t.Errorf("%s: %+v.BitWidths(%+v)=(%d, %d), want (%d, %d)", c.name, c.src, c.dst, from, to, c.wantFrom, c.wantTo)
		}
	}
}

func TestType_BitConversion(t *testing.T) {
	integer := value.Type{
		Kind:  "int",
		Width: 2,
	}

	cases := []struct {
		name string
		dst  value.Type
		want value.BitConversion
	}{
		{
			name: "sameEncoding",
			dst: value.Type{
				Kind:  "uint",
				Width: 2,
			},
			want: value.BitConversion{Kind: value.ConversionPreserve},
		},
		{
			name: "signExtension",
			dst: value.Type{
				Kind:  "uint",
				Width: 3,
			},
			want: value.BitConversion{
				Kind:   value.ConversionResize,
				From:   2,
				To:     3,
				Signed: true,
			},
		},
		{
			name: "truth",
			dst: value.Type{
				Kind:  "bool",
				Width: value.Unsized,
			},
			want: value.BitConversion{Kind: value.ConversionTruth},
		},
		{
			name: "scaleChange",
			dst: value.Type{
				Kind:  "angle",
				Width: 2,
			},
			want: value.BitConversion{Kind: value.ConversionUnknown},
		},
	}

	for _, c := range cases {
		if got := integer.BitConversion(c.dst); got != c.want {
			t.Errorf("%s: BitConversion(%+v)=%+v, want %+v", c.name, c.dst, got, c.want)
		}
	}
}
