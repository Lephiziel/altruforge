//go:build !windows

package publish

import (
	"os"
	"os/exec"
	"syscall"
)

func configureGitProcessTree(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func terminateGitProcessTree(process *os.Process) error {
	err := syscall.Kill(-process.Pid, syscall.SIGKILL)
	if err != nil {
		_ = process.Kill()
	}
	return err
}
