//go:build !windows

package cli

import (
	"os"
	"syscall"
	"testing"
)

func assertProcessTerminated(t *testing.T, pid int) {
	t.Helper()
	process, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	if err = process.Signal(syscall.Signal(0)); err == nil {
		t.Fatalf("Codex child process %d remains alive after confirmed stop", pid)
	}
}
