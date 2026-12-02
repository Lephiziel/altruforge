//go:build windows

package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestAdapterWorksWithCapturedOutput(t *testing.T) {
	adapter := os.Getenv("ALTRUFORGE_DOCKER_CLI")
	if adapter == "" {
		t.Skip("ALTRUFORGE_DOCKER_CLI is not set")
	}
	for attempt := 1; attempt <= 4; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		cmd := exec.CommandContext(ctx, adapter, "version", "--format", "{{.Client.Version}}|{{.Server.Version}}")
		cmd.WaitDelay = 2 * time.Second
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			cancel()
			t.Fatalf("captured adapter command %d failed: %v; stdout=%q; stderr=%q", attempt, err, stdout.String(), stderr.String())
		}
		cancel()
		if stdout.Len() == 0 {
			t.Fatalf("captured adapter command %d returned no Docker versions", attempt)
		}
	}
}
