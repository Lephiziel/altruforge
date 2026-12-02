//go:build windows

package executor

// Docker Desktop runs Linux workers inside its managed VM. Windows does not
// expose a POSIX UID for the bind-mounted workspace; use the container's root
// identity with all Linux capabilities dropped. This route requires live
// Windows integration evidence before it can be called verified.
func containerUser() string { return "0:0" }
