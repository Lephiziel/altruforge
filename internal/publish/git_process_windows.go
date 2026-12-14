//go:build windows

package publish

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"time"
)

func configureGitProcessTree(*exec.Cmd) {}

func terminateGitProcessTree(process *os.Process) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "taskkill.exe", "/PID", strconv.Itoa(process.Pid), "/T", "/F")
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		_ = process.Kill()
		return err
	}
	return nil
}
