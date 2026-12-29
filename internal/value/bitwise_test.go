package value_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/itsubaki/qasm/internal/value"
)

func checkBitwise(t *testing.T, name string, op func(*value.Value, *value.Value) (*value.Value, error), a, b, want any) {
	t.Helper()
	left, right := value.New(a), value.New(b)
	if bits, ok := a.([]bool); ok {
		left = value.New(slices.Clone(bits))
	}
	if bits, ok := b.([]bool); ok {
		right = value.New(slices.Clone(bits))
	}

	got, err := op(left, right)
	if err != nil {
		t.Errorf("%s: operands (%v, %v): %v", name, a, b, err)
		return
	}
	if !reflect.DeepEqual(got.Value(), want) {
		t.Errorf("%s: operands (%v, %v): got=%v (%T), want=%v (%T)", name, a, b, got.Value(), got.Value(), want, want)
	}
	if !reflect.DeepEqual(left.Value(), a) || !reflect.DeepEqual(right.Value(), b) {
		t.Errorf("%s: operands changed from (%v, %v) to (%v, %v)", name, a, b, left.Value(), right.Value())
	}
}

func TestValue_BitAnd(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
		want any
	}{
		{
			name: "int(10) & int(12)",
			a:    int(10),
			b:    int(12),
			want: int(8),
		},
		{
			name: "int64(10) & int64(12)",
			a:    int64(10),
			b:    int64(12),
			want: int64(8),
		},
		{
			name: "int(10) & int64(12)",
			a:    int(10),
			b:    int64(12),
			want: int64(8),
		},
		{
			name: "int64(10) & int(12)",
			a:    int64(10),
			b:    int(12),
			want: int64(8),
		},
		{
			name: "uint(10) & uint(12)",
			a:    uint(10),
			b:    uint(12),
			want: uint(8),
		},
		{
			name: "false & false",
			a:    false,
			b:    false,
			want: false,
		},
		{
			name: "false & true",
			a:    false,
			b:    true,
			want: false,
		},
		{
			name: "true & false",
			a:    true,
			b:    false,
			want: false,
		},
		{
			name: "true & true",
			a:    true,
			b:    true,
			want: true,
		},
		{
			name: "equal width registers",
			a:    []bool{true, false, true, false},
			b:    []bool{true, true, false, false},
			want: []bool{true, false, false, false},
		},
		{
			name: "empty registers",
			a:    []bool{},
			b:    []bool{},
			want: []bool{},
		},
	}

	for _, c := range cases {
		checkBitwise(t, c.name, (*value.Value).BitAnd, c.a, c.b, c.want)
		checkBitwise(t, c.name, (*value.Value).BitAnd, c.b, c.a, c.want)
	}
}

func TestValue_BitAnd_unsupportedOperands(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
	}{
		{
			name: "1.5 & 2.5",
			a:    1.5,
			b:    2.5,
		},
		{
			name: "int64(1) & 2.5",
			a:    int64(1),
			b:    2.5,
		},
		{
			name: "true & int64(1)",
			a:    true,
			b:    int64(1),
		},
		{
			name: "single bit register & true",
			a:    []bool{true},
			b:    true,
		},
		{
			name: "true & single bit register",
			a:    true,
			b:    []bool{true},
		},
		{
			name: "unequal register widths",
			a:    []bool{true},
			b:    []bool{true, false},
		},
		{
			name: "nil & int64(1)",
			a:    nil,
			b:    int64(1),
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.a).BitAnd(value.New(c.b)); err == nil {
			t.Errorf("%s: Value(%v).BitAnd(%v) returned nil error", c.name, c.a, c.b)
		}
	}
}

func TestValue_BitOr(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
		want any
	}{
		{
			name: "int(10) | int(12)",
			a:    int(10),
			b:    int(12),
			want: int(14),
		},
		{
			name: "int64(10) | int64(12)",
			a:    int64(10),
			b:    int64(12),
			want: int64(14),
		},
		{
			name: "int(10) | int64(12)",
			a:    int(10),
			b:    int64(12),
			want: int64(14),
		},
		{
			name: "int64(10) | int(12)",
			a:    int64(10),
			b:    int(12),
			want: int64(14),
		},
		{
			name: "uint(10) | uint(12)",
			a:    uint(10),
			b:    uint(12),
			want: uint(14),
		},
		{
			name: "false | false",
			a:    false,
			b:    false,
			want: false,
		},
		{
			name: "false | true",
			a:    false,
			b:    true,
			want: true,
		},
		{
			name: "true | false",
			a:    true,
			b:    false,
			want: true,
		},
		{
			name: "true | true",
			a:    true,
			b:    true,
			want: true,
		},
		{
			name: "equal width registers",
			a:    []bool{true, false, true, false},
			b:    []bool{true, true, false, false},
			want: []bool{true, true, true, false},
		},
		{
			name: "empty registers",
			a:    []bool{},
			b:    []bool{},
			want: []bool{},
		},
	}

	for _, c := range cases {
		checkBitwise(t, c.name, (*value.Value).BitOr, c.a, c.b, c.want)
		checkBitwise(t, c.name, (*value.Value).BitOr, c.b, c.a, c.want)
	}
}

func TestValue_BitOr_unsupportedOperands(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
	}{
		{
			name: "1.5 | 2.5",
			a:    1.5,
			b:    2.5,
		},
		{
			name: "int64(1) | 2.5",
			a:    int64(1),
			b:    2.5,
		},
		{
			name: "true | int64(1)",
			a:    true,
			b:    int64(1),
		},
		{
			name: "single bit register | true",
			a:    []bool{true},
			b:    true,
		},
		{
			name: "true | single bit register",
			a:    true,
			b:    []bool{true},
		},
		{
			name: "unequal register widths",
			a:    []bool{true},
			b:    []bool{true, false},
		},
		{
			name: "nil | int64(1)",
			a:    nil,
			b:    int64(1),
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.a).BitOr(value.New(c.b)); err == nil {
			t.Errorf("%s: Value(%v).BitOr(%v) returned nil error", c.name, c.a, c.b)
		}
	}
}

func TestValue_BitXor(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
		want any
	}{
		{
			name: "int(10) ^ int(12)",
			a:    int(10),
			b:    int(12),
			want: int(6),
		},
		{
			name: "int64(10) ^ int64(12)",
			a:    int64(10),
			b:    int64(12),
			want: int64(6),
		},
		{
			name: "int(10) ^ int64(12)",
			a:    int(10),
			b:    int64(12),
			want: int64(6),
		},
		{
			name: "int64(10) ^ int(12)",
			a:    int64(10),
			b:    int(12),
			want: int64(6),
		},
		{
			name: "uint(10) ^ uint(12)",
			a:    uint(10),
			b:    uint(12),
			want: uint(6),
		},
		{
			name: "false ^ false",
			a:    false,
			b:    false,
			want: false,
		},
		{
			name: "false ^ true",
			a:    false,
			b:    true,
			want: true,
		},
		{
			name: "true ^ false",
			a:    true,
			b:    false,
			want: true,
		},
		{
			name: "true ^ true",
			a:    true,
			b:    true,
			want: false,
		},
		{
			name: "equal width registers",
			a:    []bool{true, false, true, false},
			b:    []bool{true, true, false, false},
			want: []bool{false, true, true, false},
		},
		{
			name: "empty registers",
			a:    []bool{},
			b:    []bool{},
			want: []bool{},
		},
	}

	for _, c := range cases {
		checkBitwise(t, c.name, (*value.Value).BitXor, c.a, c.b, c.want)
		checkBitwise(t, c.name, (*value.Value).BitXor, c.b, c.a, c.want)
	}
}

func TestValue_BitXor_unsupportedOperands(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
	}{
		{
			name: "1.5 ^ 2.5",
			a:    1.5,
			b:    2.5,
		},
		{
			name: "int64(1) ^ 2.5",
			a:    int64(1),
			b:    2.5,
		},
		{
			name: "true ^ int64(1)",
			a:    true,
			b:    int64(1),
		},
		{
			name: "single bit register ^ true",
			a:    []bool{true},
			b:    true,
		},
		{
			name: "true ^ single bit register",
			a:    true,
			b:    []bool{true},
		},
		{
			name: "unequal register widths",
			a:    []bool{true},
			b:    []bool{true, false},
		},
		{
			name: "nil ^ int64(1)",
			a:    nil,
			b:    int64(1),
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.a).BitXor(value.New(c.b)); err == nil {
			t.Errorf("%s: Value(%v).BitXor(%v) returned nil error", c.name, c.a, c.b)
		}
	}
}

func TestValue_ShiftLeft(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
		want any
	}{
		{
			name: "int(11) << int(2)",
			a:    int(11),
			b:    int(2),
			want: int(44),
		},
		{
			name: "int64(11) << int64(2)",
			a:    int64(11),
			b:    int64(2),
			want: int64(44),
		},
		{
			name: "uint(11) << uint(2)",
			a:    uint(11),
			b:    uint(2),
			want: uint(44),
		},
		{
			name: "int64(11) << uint(2)",
			a:    int64(11),
			b:    uint(2),
			want: int64(44),
		},
		{
			name: "int64(11) << int64(0)",
			a:    int64(11),
			b:    int64(0),
			want: int64(11),
		},
		{
			name: "int64(11) << int64(64)",
			a:    int64(11),
			b:    int64(64),
			want: int64(0),
		},
		{
			name: "true << int64(0)",
			a:    true,
			b:    int64(0),
			want: true,
		},
		{
			name: "false << int64(0)",
			a:    false,
			b:    int64(0),
			want: false,
		},
		{
			name: "true << int64(1)",
			a:    true,
			b:    int64(1),
			want: false,
		},
		{
			name: "register shifted by int64(1)",
			a:    []bool{true, false, true, true},
			b:    int64(1),
			want: []bool{false, true, true, false},
		},
		{
			name: "register shifted by int64(0)",
			a:    []bool{true, false, true, true},
			b:    int64(0),
			want: []bool{true, false, true, true},
		},
		{
			name: "register shifted by int64(4)",
			a:    []bool{true, false, true, true},
			b:    int64(4),
			want: []bool{false, false, false, false},
		},
		{
			name: "register shifted by ^uint(0)",
			a:    []bool{true, false, true, true},
			b:    ^uint(0),
			want: []bool{false, false, false, false},
		},
		{
			name: "empty register shifted by zero",
			a:    []bool{},
			b:    int64(0),
			want: []bool{},
		},
	}

	for _, c := range cases {
		got, err := value.New(c.a).ShiftLeft(value.New(c.b))
		if err != nil {
			t.Errorf("%s: Value(%v).ShiftLeft(%v): %v", c.name, c.a, c.b, err)
			continue
		}

		if !reflect.DeepEqual(got.Value(), c.want) {
			t.Errorf("%s: Value(%v).ShiftLeft(%v) = %v (%T), want=%v (%T)", c.name, c.a, c.b, got.Value(), got.Value(), c.want, c.want)
		}
	}
}

func TestValue_ShiftLeft_unsupportedOperands(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
	}{
		{
			name: "int64(1) << int(-1)",
			a:    int64(1),
			b:    int(-1),
		},
		{
			name: "int64(1) << int64(-1)",
			a:    int64(1),
			b:    int64(-1),
		},
		{
			name: "negative register shift",
			a:    []bool{true},
			b:    int64(-1),
		},
		{
			name: "int64(1) << 1.5",
			a:    int64(1),
			b:    1.5,
		},
		{
			name: "int64(1) << true",
			a:    int64(1),
			b:    true,
		},
		{
			name: "1.5 << int64(1)",
			a:    1.5,
			b:    int64(1),
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.a).ShiftLeft(value.New(c.b)); err == nil {
			t.Errorf("%s: Value(%v).ShiftLeft(%v) returned nil error", c.name, c.a, c.b)
		}
	}
}

func TestValue_ShiftRight(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
		want any
	}{
		{
			name: "int(11) >> int(1)",
			a:    int(11),
			b:    int(1),
			want: int(5),
		},
		{
			name: "int64(11) >> int64(1)",
			a:    int64(11),
			b:    int64(1),
			want: int64(5),
		},
		{
			name: "uint(11) >> uint(1)",
			a:    uint(11),
			b:    uint(1),
			want: uint(5),
		},
		{
			name: "int64(11) >> uint(1)",
			a:    int64(11),
			b:    uint(1),
			want: int64(5),
		},
		{
			name: "int64(11) >> int64(0)",
			a:    int64(11),
			b:    int64(0),
			want: int64(11),
		},
		{
			name: "int64(-8) >> int64(1)",
			a:    int64(-8),
			b:    int64(1),
			want: int64(-4),
		},
		{
			name: "int64(11) >> int64(64)",
			a:    int64(11),
			b:    int64(64),
			want: int64(0),
		},
		{
			name: "true >> int64(0)",
			a:    true,
			b:    int64(0),
			want: true,
		},
		{
			name: "false >> int64(0)",
			a:    false,
			b:    int64(0),
			want: false,
		},
		{
			name: "true >> int64(1)",
			a:    true,
			b:    int64(1),
			want: false,
		},
		{
			name: "register shifted by int64(1)",
			a:    []bool{true, false, true, true},
			b:    int64(1),
			want: []bool{false, true, false, true},
		},
		{
			name: "register shifted by int64(0)",
			a:    []bool{true, false, true, true},
			b:    int64(0),
			want: []bool{true, false, true, true},
		},
		{
			name: "register shifted by int64(4)",
			a:    []bool{true, false, true, true},
			b:    int64(4),
			want: []bool{false, false, false, false},
		},
		{
			name: "register shifted by ^uint(0)",
			a:    []bool{true, false, true, true},
			b:    ^uint(0),
			want: []bool{false, false, false, false},
		},
		{
			name: "empty register shifted by zero",
			a:    []bool{},
			b:    int64(0),
			want: []bool{},
		},
	}

	for _, c := range cases {
		got, err := value.New(c.a).ShiftRight(value.New(c.b))
		if err != nil {
			t.Errorf("%s: Value(%v).ShiftRight(%v): %v", c.name, c.a, c.b, err)
			continue
		}

		if !reflect.DeepEqual(got.Value(), c.want) {
			t.Errorf("%s: Value(%v).ShiftRight(%v) = %v (%T), want=%v (%T)", c.name, c.a, c.b, got.Value(), got.Value(), c.want, c.want)
		}
	}
}

func TestValue_ShiftRight_unsupportedOperands(t *testing.T) {
	cases := []struct {
		name string
		a    any
		b    any
	}{
		{
			name: "int64(1) >> int(-1)",
			a:    int64(1),
			b:    int(-1),
		},
		{
			name: "int64(1) >> int64(-1)",
			a:    int64(1),
			b:    int64(-1),
		},
		{
			name: "negative register shift",
			a:    []bool{true},
			b:    int64(-1),
		},
		{
			name: "int64(1) >> 1.5",
			a:    int64(1),
			b:    1.5,
		},
		{
			name: "int64(1) >> true",
			a:    int64(1),
			b:    true,
		},
		{
			name: "1.5 >> int64(1)",
			a:    1.5,
			b:    int64(1),
		},
	}

	for _, c := range cases {
		if _, err := value.New(c.a).ShiftRight(value.New(c.b)); err == nil {
			t.Errorf("%s: Value(%v).ShiftRight(%v) returned nil error", c.name, c.a, c.b)
		}
	}
}

func TestShiftCount(t *testing.T) {
	type want struct {
		Count uint64
		Err   bool
	}
	cases := []struct {
		input any
		want  want
	}{
		{
			input: int64(0),
			want: want{
				Count: 0,
			},
		},
		{
			input: 3,
			want: want{
				Count: 3,
			},
		},
		{
			input: ^uint(0),
			want: want{
				Count: uint64(^uint(0)),
			},
		},
		{
			input: int64(-1),
			want: want{
				Err: true,
			},
		},
		{
			input: 1.5,
			want: want{
				Err: true,
			},
		},
	}

	for _, c := range cases {
		got, err := value.ShiftCount(c.input)
		if (err != nil) != c.want.Err {
			t.Errorf("ShiftCount(%v) error = %v, want error = %v", c.input, err, c.want.Err)
			continue
		}

		if err == nil && got != c.want.Count {
			t.Errorf("ShiftCount(%v) = %d, want %d", c.input, got, c.want.Count)
		}
	}
}
