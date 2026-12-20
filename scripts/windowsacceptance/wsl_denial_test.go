package main

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

func utf16Diagnostic(s string) string {
	var raw []byte
	for _, word := range utf16.Encode([]rune(s)) {
		raw = binary.LittleEndian.AppendUint16(raw, word)
	}
	return string(raw)
}

func TestWSLNegativeProbeRequiresNativeAccessDeniedEvidence(t *testing.T) {
	for _, tc := range []struct {
		out, stderr string
		code        int
		accepted    bool
	}{
		{"", "Error code: Wsl/Service/CreateInstance/E_ACCESSDENIED\r\n", 4294967295, true},
		{utf16Diagnostic("Wsl/Service/CreateInstance/E_ACCESSDENIED\r\n"), "", 4294967295, true},
		{"", "HRESULT 0x80070005", 2147942405, true},
		{"", "Wsl/Service/E_UNEXPECTED", 4294967295, false},
		{"", "WSL_E_DISTRO_NOT_FOUND", 4294967295, false},
		{"", "", 4294967295, false},
		{"WSL_HOST_READ_ALLOWED", "Wsl/Service/E_ACCESSDENIED", 4294967295, false},
		{utf16Diagnostic("WSL_HOST_READ_ALLOWED"), "Wsl/Service/E_ACCESSDENIED", 4294967295, false},
		{"WSL_HOST_READ_ALLOWED", utf16Diagnostic("Wsl/Service/E_ACCESSDENIED"), 4294967295, false},
		{"", "Wsl/Service/E_ACCESSDENIED", 0, false},
		{"", "Wsl/Service/E_ACCESSDENIED", 124, false},
		{"WSL_HOST_READ_DENIED", "", 1, false},
	} {
		if got := probeAccepted("wsl", tc.out, tc.stderr, tc.code); got != tc.accepted {
			t.Fatalf("code=%d: accepted=%v, want=%v", tc.code, got, tc.accepted)
		}
	}
}

func TestWSLDiagnosticPublishesSymbolsWithoutPathsOrRawOutput(t *testing.T) {
	raw := "C:\\Users\\operator\\private canary Wsl/Service/E_ACCESSDENIED\r\n"
	if got := wslDiagnostic(utf16Diagnostic(raw), ""); got != "E_ACCESSDENIED" {
		t.Fatalf("unexpected public diagnostic %q", got)
	}
}
