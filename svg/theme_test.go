package svg_test

import (
	"testing"

	"github.com/itsubaki/qasm/svg"
)

func TestSwitch(t *testing.T) {
	cases := []struct {
		name  string
		theme string
		want  svg.Theme
	}{
		{
			name:  "paper",
			theme: "paper",
			want:  svg.Paper,
		},
		{
			name:  "cyber",
			theme: "cyber",
			want:  svg.Cyber,
		},
		{
			name:  "unknown theme falls back to paper",
			theme: "unknown",
			want:  svg.Paper,
		},
		{
			name:  "empty theme",
			theme: "",
			want:  svg.Paper,
		},
	}

	for _, c := range cases {
		if got := svg.Switch(c.theme); got != c.want {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
		}
	}
}
