package main

import (
	"runtime"
	"strings"
	"testing"
)

func TestPackageBinaryRequiresInputs(t *testing.T) {
	err := packageBinary("", "", "", "", "", "", true)
	if err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("packageBinary() error = %v, want required-input error", err)
	}
}

func TestPackageBinaryRejectsCrossTargetSmoke(t *testing.T) {
	err := packageBinary(
		"unused-binary",
		t.TempDir(),
		"revision",
		"version",
		runtime.GOOS+"-other",
		runtime.GOARCH,
		true,
	)
	if err == nil || !strings.Contains(err.Error(), "cross-compiled") {
		t.Fatalf("packageBinary() error = %v, want cross-compiled smoke error", err)
	}
}
