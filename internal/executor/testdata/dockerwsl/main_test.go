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
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, adapter, "version", "--format", "{{.Client.Version}}|{{.Server.Version}}")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("captured adapter command failed: %v; stdout=%q; stderr=%q", err, stdout.String(), stderr.String())
	}
	if stdout.Len() == 0 {
		t.Fatal("captured adapter command returned no Docker versions")
	}
}
