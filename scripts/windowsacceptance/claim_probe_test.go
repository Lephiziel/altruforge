package main

import "testing"

func TestClaimControlsRequireValidLookupAndBodyValidationFailure(t *testing.T) {
	for _, tc := range []struct {
		method, data string
		want         bool
	}{
		{"GET", `[]`, true},
		{"GET", `[{"body":"existing public comment"}]`, true},
		{"GET", `[{"body":`, false},
		{"GET", `{"message":"access denied"}`, false},
		{"GET", `null`, false},
		{"POST", `{"message":"Validation Failed","errors":[{"field":"body","code":"missing_field"}]}`, true},
		{"POST", `{"message":"Invalid request. body wasn't supplied."}`, true},
		{"POST", `{"message":"secondary rate limit"}`, false},
		{"POST", `{"id":123,"body":"created"}`, false},
		{"POST", `{`, false},
	} {
		if got := validProbeBody(tc.method, []byte(tc.data)); got != tc.want {
			t.Fatalf("%s %q: %t", tc.method, tc.data, got)
		}
	}
}
