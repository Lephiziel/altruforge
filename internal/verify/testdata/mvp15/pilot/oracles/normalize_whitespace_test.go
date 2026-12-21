package src

import "testing"

func TestPilotNormalizeWhitespace(t *testing.T) {
	tests := []struct {
		name string
		text string
		want string
	}{
		{name: "empty", text: "", want: ""},
		{name: "whitespace only", text: " \t\n\u2003\u00a0", want: ""},
		{name: "trim and collapse", text: "  one\t two\nthree  ", want: "one two three"},
		{name: "Unicode whitespace", text: "\u2003one\u00a0two\u2003", want: "one two"},
		{name: "preserve non-whitespace", text: "a🙂b", want: "a🙂b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NormalizeWhitespace(tt.text); got != tt.want {
				t.Fatalf("NormalizeWhitespace(%q) = %q, want %q", tt.text, got, tt.want)
			}
		})
	}
}
