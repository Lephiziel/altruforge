//go:build windows

package cli

import (
	"testing"

	"golang.org/x/sys/windows"
)

func assertProcessTerminated(t *testing.T, pid int) {
	t.Helper()
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		// The fixture observed only an owned child PID; no openable process
		// object means the child is gone.
		return
	}
	defer windows.CloseHandle(handle)
	status, err := windows.WaitForSingleObject(handle, 0)
	if err != nil {
		t.Fatalf("inspect Codex child process %d liveness: %v", pid, err)
	}
	if status != windows.WAIT_OBJECT_0 {
		t.Fatalf("Codex child process %d remains alive after confirmed stop (wait status %#x)", pid, status)
	}
}
