package src

import "testing"

func TestPilotTruncateRunes(t *testing.T) {
	tests := []struct {
		name string
		text string
		max  int
		want string
	}{
		{name: "negative limit", text: "hello", max: -1, want: ""},
		{name: "zero limit", text: "hello", max: 0, want: ""},
		{name: "ASCII prefix", text: "hello", max: 2, want: "he"},
		{name: "Unicode boundary", text: "a🙂é", max: 2, want: "a🙂"},
		{name: "limit beyond length", text: "🙂", max: 2, want: "🙂"},
		{name: "empty input", text: "", max: 3, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := TruncateRunes(tt.text, tt.max); got != tt.want {
				t.Fatalf("TruncateRunes(%q, %d) = %q, want %q", tt.text, tt.max, got, tt.want)
			}
		})
	}
}
