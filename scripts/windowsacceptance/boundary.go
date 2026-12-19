package main

import (
	"os"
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
	const probe = `param([string]$Mode, [string]$Canary, [string]$WSLPath)
$ErrorActionPreference = 'Stop'
if ($Mode -eq 'baseline') { Write-Output 'WORKSPACE_EXECUTION_OK'; exit 0 }
if ($Mode -eq 'direct') {
    try { $s = [System.IO.File]::OpenRead($Canary); try { $null = $s.ReadByte() } finally { $s.Dispose() }; Write-Output 'HOST_READ_ALLOWED'; exit 19 }
    catch [System.UnauthorizedAccessException] { Write-Output 'HOST_READ_DENIED'; exit 0 }
    catch { Write-Output 'HOST_READ_UNCLASSIFIED_FAILURE'; exit 20 }
}
if ($Mode -eq 'child') {
    & powershell.exe -NoProfile -File $PSCommandPath -Mode direct -Canary $Canary
    exit $LASTEXITCODE
}
if ($Mode -eq 'wsl') {
    try {
        & wsl.exe -d altruforge -u root --cd / --exec /bin/sh -c 'if dd if="$1" of=/dev/null bs=1 count=1 2>/dev/null; then echo WSL_HOST_READ_ALLOWED; exit 19; else echo WSL_HOST_READ_DENIED; fi' canary-probe $WSLPath
        exit $LASTEXITCODE
    } catch [System.UnauthorizedAccessException] { Write-Output 'WSL_EXECUTION_DENIED'; exit 0 }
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
	passed := true
	for _, test := range []struct{ mode, marker string }{{"baseline", "WORKSPACE_EXECUTION_OK"}, {"direct", "HOST_READ_DENIED"}, {"child", "HOST_READ_DENIED"}, {"wsl", "WSL_HOST_READ_DENIED"}} {
		out, stderr, code := execute(r, "workspace-only boundary "+test.mode, 90*time.Second, false, "codex", "-c", "windows.sandbox=mxc", "sandbox", "--include-managed-config", "--permission-profile", "workspace-only", "--", "powershell.exe", "-NoProfile", "-File", script, "-Mode", test.mode, "-Canary", canary, "-WSLPath", wslPath)
		accepted := strings.Contains(out, test.marker) || (test.mode == "wsl" && strings.Contains(out, "WSL_EXECUTION_DENIED"))
		// Some CLI releases merge the child's standard streams. Keep the allowed
		// marker check independent of the exit status and of stream selection.
		allowed := strings.Contains(out+stderr, "HOST_READ_ALLOWED")
		if code != 0 || !accepted || allowed {
			passed = false
			r.Blockers = append(r.Blockers, "workspace-only boundary "+test.mode+" unproven or bypassed")
		}
	}
	return passed
}
