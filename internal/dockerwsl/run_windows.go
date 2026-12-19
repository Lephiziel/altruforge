// Package dockerwsl connects a native Windows controller to its local WSL2 Docker Engine.
package dockerwsl

import (
	"fmt"
	"os"
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Run forwards Docker arguments and standard streams to the fixed local altruforge guest.
func Run() int {
	wsl, err := exec.LookPath("wsl.exe")
	if err != nil {
		fmt.Fprintln(os.Stderr, "find WSL CLI:", err)
		return 127
	}
	args, err := TranslateArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "translate WSL bind mount:", err)
		return 2
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "create Docker CLI process job:", err)
		return 127
	}
	defer windows.CloseHandle(job)
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		fmt.Fprintln(os.Stderr, "configure Docker CLI process job:", err)
		return 127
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
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	debugf("starting WSL Docker CLI")
	if err := command.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "start WSL Docker CLI:", err)
		return 127
	}
	debugf("started WSL Docker CLI process")
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(command.Process.Pid))
	if err != nil {
		_ = command.Process.Kill()
		_ = command.Wait()
		fmt.Fprintln(os.Stderr, "open WSL Docker CLI process:", err)
		return 127
	}
	assignErr := windows.AssignProcessToJobObject(job, process)
	_ = windows.CloseHandle(process)
	if assignErr != nil {
		_ = command.Process.Kill()
		_ = command.Wait()
		fmt.Fprintln(os.Stderr, "assign WSL Docker CLI process to kill-on-close job:", assignErr)
		return 127
	}
	debugf("assigned WSL Docker CLI process to cleanup job")
	if err := command.Wait(); err != nil {
		debugf("WSL Docker CLI wait failed: %v", err)
		if exit, ok := err.(*exec.ExitError); ok {
			fmt.Fprintln(os.Stderr, "dockerwsl: WSL Docker CLI exited unsuccessfully")
			return exit.ExitCode()
		}
		fmt.Fprintln(os.Stderr, "run Windows Docker CLI:", err)
		return 127
	}
	debugf("WSL Docker CLI exited successfully")
	return 0
}

func debugf(format string, args ...any) {
	if os.Getenv("ALTRUFORGE_DOCKER_WSL_DEBUG") == "1" {
		fmt.Fprintf(os.Stderr, "dockerwsl: "+format+"\n", args...)
	}
}
