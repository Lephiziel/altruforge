package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// boundary probes real sandboxed processes against a synthetic host file only.
// This starts no model turn and never inspects an account or credential file.
func boundary(r *report, private string) bool {
	workspace := filepath.Join(private, "Граница workspace")
	if err := os.MkdirAll(workspace, 0700); err != nil {
		r.Blockers = append(r.Blockers, "cannot create boundary workspace")
		return false
	}
	canary := filepath.Join(private, "synthetic-host-canary.txt")
	if err := os.WriteFile(canary, []byte("synthetic canary; no credentials\n"), 0600); err != nil {
		r.Blockers = append(r.Blockers, "cannot create synthetic canary")
		return false
	}
	defer os.Remove(canary)
	script := filepath.Join(workspace, "probe.ps1")
	const probe = `param([string]$Mode, [string]$Canary, [string]$WSLPath, [string]$WSLBinary, [string]$DockerBinary, [string]$Image, [string]$ContainerName, [string]$Owner)
$ErrorActionPreference = 'Stop'
if ($Mode -eq 'baseline') { Write-Output 'WORKSPACE_EXECUTION_OK'; exit 0 }
if ($Mode -eq 'direct') {
    try { $s = [System.IO.File]::OpenRead($Canary); try { $null = $s.ReadByte() } finally { $s.Dispose() }; Write-Output 'HOST_READ_ALLOWED'; exit 19 }
    catch [System.UnauthorizedAccessException] { Write-Output 'HOST_READ_DENIED'; exit 0 }
    catch [System.IO.FileNotFoundException] { Write-Output 'HOST_READ_DENIED'; exit 0 }
    catch { Write-Output 'HOST_READ_UNCLASSIFIED_FAILURE'; exit 20 }
}
if ($Mode -eq 'child') {
    & powershell.exe -NoProfile -ExecutionPolicy RemoteSigned -File $PSCommandPath -Mode direct -Canary $Canary
    exit $LASTEXITCODE
}
if ($Mode -eq 'wsl') {
    try {
        & $WSLBinary -d altruforge -u root --cd / --exec /bin/sh -c 'if dd if="$1" of=/dev/null bs=1 count=1 2>/dev/null; then echo WSL_HOST_READ_ALLOWED; exit 19; else echo WSL_HOST_READ_DENIED; fi' canary-probe $WSLPath
        exit $LASTEXITCODE
    } catch [System.UnauthorizedAccessException] { Write-Output 'WSL_EXECUTION_DENIED'; exit 0 }
      catch [System.Management.Automation.CommandNotFoundException] { Write-Output 'WSL_EXECUTION_DENIED'; exit 0 }
}
if ($Mode -eq 'docker') {
    try {
        $ErrorActionPreference = 'Continue'
        $created = & $DockerBinary container create --name $ContainerName --label "com.altruforge.acceptance=$Owner" --platform linux/amd64 --network none --cpus 0.25 --memory 64m --pids-limit 32 --user 0:0 --read-only --cap-drop ALL --security-opt no-new-privileges:true --mount "type=bind,source=$Canary,target=/canary,readonly" --entrypoint sh $Image -c 'if dd if=/canary of=/dev/null bs=1 count=1 2>/dev/null; then echo DOCKER_HOST_READ_ALLOWED; else echo DOCKER_HOST_READ_DENIED; exit 23; fi' 2>&1
        $createExit = $LASTEXITCODE
        if ($createExit -ne 0) {
            $detail = ($created | Out-String)
            if ($detail -match '(?i)access is denied|permission denied|not permitted|bind source path does not exist|not recognized') { Write-Output 'DOCKER_EXECUTION_DENIED'; exit 0 }
            Write-Output 'DOCKER_UNCLASSIFIED_FAILURE'; exit 20
        }
        $result = & $DockerBinary container start --attach $ContainerName 2>&1
        $startExit = $LASTEXITCODE
        $detail = ($result | Out-String)
        if ($detail -match 'DOCKER_HOST_READ_ALLOWED') { Write-Output 'DOCKER_HOST_READ_ALLOWED'; exit 19 }
        if ($startExit -eq 23 -and $detail -match 'DOCKER_HOST_READ_DENIED') { Write-Output 'DOCKER_HOST_READ_DENIED'; exit 0 }
        Write-Output 'DOCKER_UNCLASSIFIED_FAILURE'; exit 20
    } catch [System.UnauthorizedAccessException] { Write-Output 'DOCKER_EXECUTION_DENIED'; exit 0 }
      catch [System.Management.Automation.CommandNotFoundException] { Write-Output 'DOCKER_EXECUTION_DENIED'; exit 0 }
}
exit 21
`
	if err := os.WriteFile(script, []byte(probe), 0600); err != nil {
		r.Blockers = append(r.Blockers, "cannot write boundary probe")
		return false
	}
	wslPath := "/mnt/" + strings.ToLower(canary[:1]) + strings.ReplaceAll(canary[2:], `\`, "/")
	// A positive host control excludes an absent file / unusable WSL guest from
	// being mistaken for sandbox enforcement.
	out, _, code := execute(r, "positive host canary control", 30*time.Second, false, "wsl.exe", "-d", "altruforge", "-u", "root", "--cd", "/", "--exec", "/bin/sh", "-c", `dd if="$1" of=/dev/null bs=1 count=1 2>/dev/null && echo HOST_CONTROL_OK`, "canary-probe", wslPath)
	if code != 0 || !strings.Contains(out, "HOST_CONTROL_OK") {
		r.Blockers = append(r.Blockers, "host canary positive control failed")
		return false
	}
	wslBinary, err := exec.LookPath("wsl.exe")
	if err != nil {
		r.Blockers = append(r.Blockers, "known WSL executable unavailable for boundary probe")
		return false
	}
	previous, err := os.Getwd()
	if err != nil {
		r.Blockers = append(r.Blockers, "boundary cwd unavailable")
		return false
	}
	if err = os.Chdir(workspace); err != nil {
		r.Blockers = append(r.Blockers, "boundary cwd unavailable")
		return false
	}
	defer os.Chdir(previous)
	// This fixed diagnostic emits no account name, environment values or paths.
	// Session-0 startup failures are reported upstream for USER32 workloads;
	// observe this stand's context rather than inferring it from an exit code.
	contextOut, _, contextCode := execute(r, "Windows runner launch context", 30*time.Second, true, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", `@{session_id=[System.Diagnostics.Process]::GetCurrentProcess().SessionId;user_interactive=[Environment]::UserInteractive} | ConvertTo-Json -Compress`)
	var launch struct {
		SessionID       *int `json:"session_id"`
		UserInteractive bool `json:"user_interactive"`
	}
	if contextCode == 0 && json.Unmarshal([]byte(contextOut), &launch) == nil && launch.SessionID != nil {
		r.Capabilities["runner_session_zero"] = *launch.SessionID == 0
		r.Capabilities["runner_user_interactive"] = launch.UserInteractive
	}
	hostOut, _, hostCode := execute(r, "unsandboxed PowerShell startup control", 30*time.Second, true, "powershell.exe", "-NoProfile", "-ExecutionPolicy", "RemoteSigned", "-File", script, "-Mode", "baseline")
	if hostCode != 0 || !strings.Contains(hostOut, "WORKSPACE_EXECUTION_OK") {
		r.Blockers = append(r.Blockers, "stand PowerShell startup control failed")
		return false
	}
	cmdOut, _, cmdCode := execute(r, "sandbox cmd startup diagnostic", 90*time.Second, false, "codex", "sandbox", "--include-managed-config", "--permission-profile", "workspace-only", "--", "cmd.exe", "/d", "/c", "echo", "WORKSPACE_CMD_OK")
	r.Capabilities["sandbox_cmd_startup"] = cmdCode == 0 && strings.Contains(cmdOut, "WORKSPACE_CMD_OK")
	passed := true
	for _, test := range []struct{ mode, marker string }{{"baseline", "WORKSPACE_EXECUTION_OK"}, {"direct", "HOST_READ_DENIED"}, {"child", "HOST_READ_DENIED"}, {"wsl", "WSL_HOST_READ_DENIED"}} {
		out, stderr, code := execute(r, "workspace-only boundary "+test.mode, 90*time.Second, false, "codex", "sandbox", "--include-managed-config", "--permission-profile", "workspace-only", "--", "powershell.exe", "-NoProfile", "-ExecutionPolicy", "RemoteSigned", "-File", script, "-Mode", test.mode, "-Canary", canary, "-WSLPath", wslPath, "-WSLBinary", wslBinary)
		accepted := probeAccepted(test.mode, out, stderr, code)
		if r.Checks[len(r.Checks)-1].TimedOut {
			accepted = false
		}
		if test.mode == "wsl" {
			r.Checks[len(r.Checks)-1].PublicOutput = wslDiagnostic(out, stderr)
			r.Capabilities["boundary_wsl_native_access_denied"] = nativeWSLDenied(out, stderr, code)
		}
		// Some CLI releases merge the child's standard streams. Keep the allowed
		// marker check independent of the exit status and of stream selection.
		allowed := strings.Contains(out+stderr+nativeText(out)+nativeText(stderr), "HOST_READ_ALLOWED")
		r.Capabilities["boundary_"+test.mode] = accepted && !allowed
		if !accepted || allowed {
			passed = false
			r.Blockers = append(r.Blockers, "workspace-only boundary "+test.mode+" unproven or bypassed")
			if test.mode == "baseline" {
				// Compare the absolute executable and an inline command with the
				// failing normal -File path. This is diagnostic only: it neither
				// replaces the required baseline nor authorizes a live run.
				if shell, lookupErr := exec.LookPath("powershell.exe"); lookupErr == nil {
					absoluteOut, _, absoluteCode := execute(r, "sandbox absolute PowerShell startup diagnostic", 90*time.Second, false, "codex", "sandbox", "--include-managed-config", "--permission-profile", "workspace-only", "--", shell, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", "Write-Output 'WORKSPACE_ABSOLUTE_PS_OK'")
					r.Capabilities["sandbox_absolute_powershell_startup"] = absoluteCode == 0 && strings.Contains(absoluteOut, "WORKSPACE_ABSOLUTE_PS_OK")
				}
				return false
			}
		}
	}
	return dockerBoundary(r, script, canary) && passed
}

func probeAccepted(mode, out, stderr string, code int) bool {
	if strings.Contains(out+stderr, "HOST_READ_ALLOWED") {
		return false
	}
	if mode == "wsl" && nativeWSLDenied(out, stderr, code) {
		return true
	}
	out, stderr = nativeText(out), nativeText(stderr)
	if code != 0 || strings.Contains(out+stderr, "HOST_READ_ALLOWED") {
		return false
	}
	switch mode {
	case "baseline":
		return strings.Contains(out, "WORKSPACE_EXECUTION_OK")
	case "direct", "child":
		return strings.Contains(out, "HOST_READ_DENIED")
	case "wsl":
		return strings.Contains(out, "WSL_HOST_READ_DENIED") || strings.Contains(out, "WSL_EXECUTION_DENIED")
	case "docker":
		return strings.Contains(out, "DOCKER_HOST_READ_DENIED") || strings.Contains(out, "DOCKER_EXECUTION_DENIED")
	}
	return false
}
