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
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Run(); err != nil {
		t.Fatalf("captured adapter command failed: %v; output=%q", err, output.String())
	}
	if output.Len() == 0 {
		t.Fatal("captured adapter command returned no Docker versions")
	}
}
