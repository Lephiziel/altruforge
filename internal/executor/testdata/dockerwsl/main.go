// Command dockerwsl adapts Windows bind-mount source paths for a Linux Docker
// Engine hosted in the same machine's WSL2 VM. It is used only by the Windows
// live-integration workflow; production Docker Desktop uses its own path
// translation.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	docker, err := exec.LookPath("docker.exe")
	if err != nil {
		fmt.Fprintln(os.Stderr, "find Windows Docker CLI:", err)
		os.Exit(127)
	}
	args := os.Args[1:]
	for i, arg := range args {
		if strings.HasPrefix(arg, "type=bind,") {
			args[i], err = translateBindSource(arg)
			if err != nil {
				fmt.Fprintln(os.Stderr, "translate WSL bind mount:", err)
				os.Exit(2)
			}
		}
	}
	command := exec.Command(docker, args...)
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	command.Stdin = os.Stdin
	if err := command.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			os.Exit(exit.ExitCode())
		}
		fmt.Fprintln(os.Stderr, "run Windows Docker CLI:", err)
		os.Exit(127)
	}
}

func translateBindSource(mount string) (string, error) {
	fields := strings.Split(mount, ",")
	found := false
	for i, field := range fields {
		if !strings.HasPrefix(field, "source=") {
			continue
		}
		if found {
			return "", fmt.Errorf("duplicate source option")
		}
		found = true
		source := strings.TrimPrefix(field, "source=")
		drive := filepath.VolumeName(source)
		if len(drive) != 2 || drive[1] != ':' {
			return "", fmt.Errorf("expected an absolute drive-letter source, got %q", source)
		}
		relative := strings.TrimLeft(source[len(drive):], `\\/`)
		relative = strings.ReplaceAll(relative, `\`, "/")
		fields[i] = "source=/mnt/" + strings.ToLower(drive[:1])
		if relative != "" {
			fields[i] += "/" + relative
		}
	}
	if !found {
		return "", fmt.Errorf("bind mount has no source option")
	}
	return strings.Join(fields, ","), nil
}
