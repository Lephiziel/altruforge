// Package gitcmd supplies platform options for trusted native Git processes.
package gitcmd

import "runtime"

// Args enables long paths for each Windows Git process. Repository-local
// core.longpaths alone is not sufficient for every Git plumbing command.
// This does not change system or user Git configuration.
func Args(args ...string) []string {
	if runtime.GOOS == "windows" {
		return append([]string{"-c", "core.longpaths=true"}, args...)
	}
	return append([]string(nil), args...)
}
