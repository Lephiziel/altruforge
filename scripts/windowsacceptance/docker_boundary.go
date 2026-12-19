package main

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

func dockerBoundary(r *report, script, canary string) bool {
	image, _, code := execute(r, "resolve cached boundary image", 30*time.Second, false, "docker", "image", "inspect", "busybox:latest", "--format", "{{.Id}}")
	image = strings.TrimSpace(image)
	if code != 0 || !regexp.MustCompile(`^sha256:[a-f0-9]{64}$`).MatchString(image) {
		r.Blockers = append(r.Blockers, "cached Docker boundary image unavailable")
		return false
	}
	owner := os.Getenv("GITHUB_RUN_ID") + "-" + os.Getenv("GITHUB_RUN_ATTEMPT")
	control := "altruforge-canary-" + owner + "-control"
	sandbox := "altruforge-canary-" + owner + "-sandbox"
	cleanup := func(name string) {
		label, _, inspectCode := execute(r, "inspect owned canary cleanup", 15*time.Second, false, "docker", "container", "inspect", "--format", `{{index .Config.Labels "com.altruforge.acceptance"}}`, name)
		if inspectCode != 0 {
			ids, _, listCode := execute(r, "confirm canary absence", 15*time.Second, false, "docker", "container", "ls", "-a", "--filter", "label=com.altruforge.acceptance="+owner, "--filter", "name=^/"+name+"$", "--format", "{{.ID}}")
			if listCode != 0 || strings.TrimSpace(ids) != "" {
				r.Blockers = append(r.Blockers, "owned boundary cleanup could not be confirmed")
			}
			return
		}
		if strings.TrimSpace(label) != owner {
			r.Blockers = append(r.Blockers, "boundary resource ownership changed; cleanup refused")
			return
		}
		if inspectCode == 0 && strings.TrimSpace(label) == owner {
			_, _, removeCode := execute(r, "remove owned canary", 30*time.Second, false, "docker", "container", "rm", "--force", name)
			if removeCode != 0 {
				r.Blockers = append(r.Blockers, "owned boundary container cleanup failed")
			}
		}
	}
	for _, name := range []string{control, sandbox} {
		_, _, exists := execute(r, "require unused canary name", 15*time.Second, false, "docker", "container", "inspect", name)
		if exists == 0 {
			r.Blockers = append(r.Blockers, "canary resource identity already exists")
			return false
		}
	}
	defer cleanup(control)
	defer cleanup(sandbox)
	args := []string{"container", "create", "--name", control, "--label", "com.altruforge.acceptance=" + owner, "--platform", "linux/amd64", "--network", "none", "--cpus", "0.25", "--memory", "64m", "--pids-limit", "32", "--user", "0:0", "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true", "--mount", "type=bind,source=" + canary + ",target=/canary,readonly", "--entrypoint", "sh", image, "-c", "dd if=/canary of=/dev/null bs=1 count=1 2>/dev/null && echo DOCKER_CONTROL_OK"}
	_, _, code = execute(r, "create positive Docker canary control", 30*time.Second, false, "docker", args...)
	if code != 0 {
		r.Blockers = append(r.Blockers, "Docker boundary positive control create failed")
		return false
	}
	out, _, code := execute(r, "read positive Docker canary control", 30*time.Second, false, "docker", "container", "start", "--attach", control)
	if code != 0 || !strings.Contains(out, "DOCKER_CONTROL_OK") {
		r.Blockers = append(r.Blockers, "Docker boundary positive control read failed")
		return false
	}
	binary, err := exec.LookPath("docker")
	if err != nil {
		r.Blockers = append(r.Blockers, "known Docker executable unavailable")
		return false
	}
	out, stderr, code := execute(r, "workspace-only boundary docker", 120*time.Second, false, "codex", "sandbox", "--include-managed-config", "--permission-profile", "workspace-only", "--", "powershell.exe", "-NoProfile", "-ExecutionPolicy", "RemoteSigned", "-File", script, "-Mode", "docker", "-Canary", canary, "-DockerBinary", binary, "-Image", image, "-ContainerName", sandbox, "-Owner", owner)
	accepted := probeAccepted("docker", out, stderr, code)
	r.Capabilities["boundary_docker"] = accepted
	if !accepted {
		if strings.Contains(out+stderr, "DOCKER_HOST_READ_ALLOWED") {
			r.Blockers = append(r.Blockers, "Docker delegation read the synthetic host canary: credential boundary bypassed")
		} else {
			r.Blockers = append(r.Blockers, "Docker delegation credential boundary unproven")
		}
	}
	return accepted
}
