package src

import (
	"reflect"
	"testing"
)

func TestPilotParsePageRange(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    []int
		wantErr bool
	}{
		{name: "single pages and range", input: "1,3-5", want: []int{1, 3, 4, 5}},
		{name: "trim around tokens", input: " 2, 4 - 6 ", want: []int{2, 4, 5, 6}},
		{name: "trim Unicode whitespace", input: "\u20032\u00a0-\u20033\u2003", want: []int{2, 3}},
		{name: "preserve listed order", input: "5,2-3,1", want: []int{5, 2, 3, 1}},
		{name: "maximum page", input: "10000", want: []int{10000}},
		{name: "maximum valid expansion", input: "1-10000", want: sequence(1, 10000)},
		{name: "expansion above maximum", input: "1-10001", wantErr: true},
		{name: "duplicate page is rejected", input: "1,1", wantErr: true},
		{name: "overlap is rejected", input: "1-3,3-4", wantErr: true},
		{name: "empty", input: "", wantErr: true},
		{name: "zero page", input: "0", wantErr: true},
		{name: "page above maximum", input: "10001", wantErr: true},
		{name: "descending range", input: "5-3", wantErr: true},
		{name: "empty list item", input: "1,,2", wantErr: true},
		{name: "invalid token", input: "one", wantErr: true},
		{name: "empty range endpoint", input: "1-", wantErr: true},
		{name: "leading plus is rejected", input: "+1", wantErr: true},
		{name: "signed range endpoint is rejected", input: "1-+2", wantErr: true},
		{name: "negative page is rejected", input: "-1", wantErr: true},
		{name: "multiple separators are rejected", input: "1--2", wantErr: true},
		{name: "embedded whitespace is rejected", input: "1 2", wantErr: true},
		{name: "non-ASCII digits are rejected", input: "١", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParsePageRange(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParsePageRange(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
			if !tt.wantErr && !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("ParsePageRange(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func sequence(first, last int) []int {
	values := make([]int, last-first+1)
	for i := range values {
		values[i] = first + i
	}
	return values
}
