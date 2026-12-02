// Command dockerwsl adapts Windows bind-mount source paths and runs the Linux
// Docker CLI inside the same machine's WSL2 guest. It is used only by the
// Windows live-integration workflow; production Docker Desktop uses its own
// path translation.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func main() {
	wsl, err := exec.LookPath("wsl.exe")
	if err != nil {
		fmt.Fprintln(os.Stderr, "find WSL CLI:", err)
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
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "create Docker CLI process job:", err)
		os.Exit(127)
	}
	defer windows.CloseHandle(job)
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		fmt.Fprintln(os.Stderr, "configure Docker CLI process job:", err)
		os.Exit(127)
	}
	wslArgs := []string{
		// Do not inherit a Windows test-workspace cwd that WSL may need to
		// translate through an automounted drive.
		"-d", "altruforge", "-u", "root", "--cd", "/", "--exec", "env", "-i",
		"HOME=/root",
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"DOCKER_HOST=unix:///var/run/docker.sock",
		"docker",
	}
	wslArgs = append(wslArgs, args...)
	command := exec.Command(wsl, wslArgs...)
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	debugf("starting WSL Docker CLI")
	if err := command.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "start WSL Docker CLI:", err)
		os.Exit(127)
	}
	debugf("started WSL Docker CLI process")
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(command.Process.Pid))
	if err != nil {
		_ = command.Process.Kill()
		_ = command.Wait()
		fmt.Fprintln(os.Stderr, "open WSL Docker CLI process:", err)
		os.Exit(127)
	}
	assignErr := windows.AssignProcessToJobObject(job, process)
	_ = windows.CloseHandle(process)
	if assignErr != nil {
		_ = command.Process.Kill()
		_ = command.Wait()
		fmt.Fprintln(os.Stderr, "assign WSL Docker CLI process to kill-on-close job:", assignErr)
		os.Exit(127)
	}
	debugf("assigned WSL Docker CLI process to cleanup job")
	if err := command.Wait(); err != nil {
		debugf("WSL Docker CLI wait failed: %v", err)
		if exit, ok := err.(*exec.ExitError); ok {
			fmt.Fprintln(os.Stderr, "dockerwsl: WSL Docker CLI exited unsuccessfully")
			os.Exit(exit.ExitCode())
		}
		fmt.Fprintln(os.Stderr, "run Windows Docker CLI:", err)
		os.Exit(127)
	}
	debugf("WSL Docker CLI exited successfully")
}

func debugf(format string, args ...any) {
	if os.Getenv("ALTRUFORGE_DOCKER_WSL_DEBUG") == "1" {
		fmt.Fprintf(os.Stderr, "dockerwsl: "+format+"\n", args...)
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
