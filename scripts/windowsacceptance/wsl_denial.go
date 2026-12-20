package main

import (
	"encoding/binary"
	"regexp"
	"strings"
	"unicode/utf16"
)

var wslAccessDenied = regexp.MustCompile(`(?i)(?:^|[/\s])E_ACCESSDENIED(?:$|\s)|\b0x80070005\b`)
var wslErrorSymbol = regexp.MustCompile(`\b(?:WSL_)?E_[A-Z0-9_]{1,80}\b`)

// Native WSL diagnostics can be UTF-16LE even when the outer CLI uses pipes.
// Only classification uses decoded text; evidence retains the original hashes.
func nativeText(s string) string {
	raw := []byte(s)
	bom := len(raw) >= 2 && raw[0] == 0xff && raw[1] == 0xfe
	if bom {
		raw = raw[2:]
	}
	if len(raw)%2 != 0 || (!bom && (len(raw) < 4 || strings.Count(s, "\x00") < len(raw)/4)) || len(raw) == 0 {
		return s
	}
	words := make([]uint16, len(raw)/2)
	for i := range words {
		words[i] = binary.LittleEndian.Uint16(raw[i*2:])
	}
	return string(utf16.Decode(words))
}

func nativeWSLDenied(out, stderr string, code int) bool {
	text := nativeText(out) + "\n" + nativeText(stderr)
	if strings.Contains(out+stderr+"\n"+text, "HOST_READ_ALLOWED") {
		return false
	}
	// Do not accept generic process-start errors, missing distributions, timeouts
	// or arbitrary nonzero exits. A native access-denied diagnostic is required.
	switch code {
	case 5, -1, 4294967295, 2147942405:
		return wslAccessDenied.MatchString(text)
	}
	return false
}

func wslDiagnostic(out, stderr string) string {
	// Expose only bounded symbolic error names from this synthetic probe.
	// Full command output, account data and private paths stay out of artifacts.
	symbols := wslErrorSymbol.FindAllString(nativeText(out)+"\n"+nativeText(stderr), 4)
	return strings.Join(symbols, " ")
}
