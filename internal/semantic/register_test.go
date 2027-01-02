package semantic_test

import (
	"testing"

	"github.com/itsubaki/qasm/internal/index"
	"github.com/itsubaki/qasm/internal/semantic"
)

func TestWireView_Collision(t *testing.T) {
	cases := []struct {
		name string
		a    semantic.WireView
		b    semantic.WireView
		want semantic.Match
	}{
		{
			name: "separateRegisters",
			a:    semantic.RegisterView("q", 3),
			b:    semantic.RegisterView("r", 3),
			want: semantic.Disjoint,
		},
		{
			name: "sameDynamicRegister",
			a:    semantic.RegisterView("q", index.Unknown),
			b:    semantic.RegisterView("q", index.Unknown),
			want: semantic.Overlap,
		},
		{
			name: "sameSuffix",
			a:    append(semantic.RegisterView("a", index.Unknown), semantic.RegisterView("q", 1)...),
			b:    append(semantic.RegisterView("b", index.Unknown), semantic.RegisterView("q", 1)...),
			want: semantic.Overlap,
		},
		{
			name: "differentPositions",
			a:    append(semantic.RegisterView("q", 1), semantic.RegisterView("r", 1)...),
			b:    append(semantic.RegisterView("r", 1), semantic.RegisterView("q", 1)...),
			want: semantic.Disjoint,
		},
		{
			name: "unresolvedAlignment",
			a:    append(semantic.RegisterView("a", index.Unknown), semantic.RegisterView("q", 1)...),
			b:    append(semantic.RegisterView("q", 1), semantic.RegisterView("b", index.Unknown)...),
			want: semantic.Unknown,
		},
	}

	for _, c := range cases {
		if _, got := semantic.Collision(c.a, c.b); got != c.want {
			t.Errorf("%s: Collision(%v, %v) = %v, want %v", c.name, c.a, c.b, got, c.want)
		}

		if _, got := semantic.Collision(c.b, c.a); got != c.want {
			t.Errorf("%s: Collision(%v, %v) = %v, want %v", c.name, c.b, c.a, got, c.want)
		}
	}
}
