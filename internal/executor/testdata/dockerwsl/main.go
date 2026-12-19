//go:build windows

// This compatibility entry point is retained for the hosted integration workflow.
package main

import (
	"github.com/Lephiziel/altruforge/internal/dockerwsl"
	"os"
)

func main() { os.Exit(dockerwsl.Run()) }
