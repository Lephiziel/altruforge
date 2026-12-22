// Package executor runs project commands in disposable, resource-limited Docker
// containers. It never exposes the Docker API socket or host credentials to a
// worker container.
package executor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Lephiziel/altruforge/internal/manifest"
	"github.com/google/uuid"
)

const (
	defaultMaxLogBytes = 1 << 20
	containerWorkDir   = "/workspace"
	cleanupTimeout     = 30 * time.Second
	commandWaitDelay   = 2 * time.Second
	egressProxyImage   = "ubuntu/squid:6.13-25.04_edge"
)

var (
	digestPattern = regexp.MustCompile(`@sha256:[0-9a-f]{64}$`)
	redactPattern = regexp.MustCompile(`(?i)(authorization\s*:\s*bearer\s+|(?:access[_-]?token|token|password|secret|credential|api[_-]?key|private[_-]?key)\s*[=:]\s*)[^\s"']+`)
	secretName    = regexp.MustCompile(`(?i)(TOKEN|SECRET|PASSWORD|CREDENTIAL|PRIVATE.?KEY|API.?KEY)`)
	knownSecret   = regexp.MustCompile(`(?i)(?:gh[pousr]_[A-Za-z0-9_]{20,}|github_pat_[A-Za-z0-9_]{20,}|AKIA[0-9A-Z]{16}|eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,})`)
	imageRef      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@-]{0,254}$`)
	secretArgFlag = regexp.MustCompile(`(?i)^--?(?:access[-_]?token|token|password|secret|credential|api[-_]?key|private[-_]?key)$`)
)

// Executor uses the Docker CLI as a host-side client. Docker must be installed
// and its daemon must be reachable by the current user.
type Executor struct {
	Docker      string
	RunID       string
	MaxLogBytes int
}

// Identity pins all execution properties that affect compatibility on resume.
type Identity struct {
	Image             string  `json:"image"`
	ImageDigest       string  `json:"image_digest"`
	Platform          string  `json:"platform"`
	DockerClient      string  `json:"docker_client_version"`
	DockerServer      string  `json:"docker_server_version"`
	CPUs              float64 `json:"cpus"`
	MemoryMB          int     `json:"memory_mb"`
	NetworkMode       string  `json:"network_mode"`
	NetworkPolicyHash string  `json:"network_policy_sha256"`
	EgressProxyImage  string  `json:"egress_proxy_image,omitempty"`
}

// PreparedExecution can be produced only after a resolved identity has been
// passed to the caller's durable checkpoint function or restored from one.
// Its fields are private so Run cannot accept an unpinned raw manifest.
type PreparedExecution struct {
	execution manifest.Execution
	identity  Identity
}

// IdentityCheckpoint must durably persist the resolved execution identity and
// return only after the checkpoint commit succeeds.
type IdentityCheckpoint func(context.Context, Identity) error

// Workspace is a private directory created by PrepareWorkspace. Only this
// directory is bind-mounted into a worker.
type Workspace struct {
	path string
}

func (w *Workspace) Path() string {
	if w == nil {
		return ""
	}
	return w.path
}

// Cleanup removes only a workspace created by PrepareWorkspace.
func (w *Workspace) Cleanup() error {
	if w == nil || w.path == "" {
		return nil
	}
	path := w.path
	w.path = ""
	return os.RemoveAll(path)
}

// PrepareWorkspace creates a new, dedicated workspace under parent (or the
// operating system's temporary directory when parent is empty).
func PrepareWorkspace(parent string) (*Workspace, error) {
	if parent == "" {
		parent = os.TempDir()
	}
	abs, err := filepath.Abs(parent)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace parent: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace parent symlinks: %w", err)
	}
	parent = resolved
	path, err := os.MkdirTemp(parent, "altruforge-work-")
	if err != nil {
		return nil, fmt.Errorf("create dedicated workspace: %w", err)
	}
	if err := os.Chmod(path, 0o700); err != nil {
		_ = os.RemoveAll(path)
		return nil, fmt.Errorf("restrict workspace permissions: %w", err)
	}
	return &Workspace{path: path}, nil
}

// OpenWorkspace attaches to an existing project workspace after rejecting
// symlinked roots. The caller must identify the pinned run workspace.
func OpenWorkspace(path string) (*Workspace, error) {
	if path == "" {
		return nil, errors.New("workspace path is required")
	}
	if err := validateWorkspace(path); err != nil {
		return nil, fmt.Errorf("validate project workspace: %w", err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	return &Workspace{path: abs}, nil
}

// Resolve pulls the configured image if needed and requires a registry digest
// for the requested platform before any project command can start. For an
// allow-list it also pins the Squid egress-filter image.
func (e Executor) Resolve(ctx context.Context, execution manifest.Execution) (Identity, error) {
	if err := validateExecution(execution); err != nil {
		return Identity{}, err
	}
	docker := e.docker()
	clientVersion, serverVersion, err := engineVersions(ctx, docker)
	if err != nil {
		return Identity{}, fmt.Errorf("verify Docker Engine capability: %w", err)
	}
	if err := verifyResourceCapabilities(ctx, docker); err != nil {
		return Identity{}, err
	}
	image, err := e.resolveImage(ctx, docker, execution.Image, execution.Platform)
	if err != nil {
		return Identity{}, fmt.Errorf("resolve worker image: %w", err)
	}
	proxyImage := ""
	if execution.Network.Mode == "allowlist" {
		proxyImage, err = e.resolveImage(ctx, docker, egressProxyImage, execution.Platform)
		if err != nil {
			return Identity{}, fmt.Errorf("resolve pinned egress proxy image: %w", err)
		}
	}
	return Identity{
		Image:             image,
		ImageDigest:       image[strings.LastIndex(image, "@")+1:],
		Platform:          execution.Platform,
		DockerClient:      clientVersion,
		DockerServer:      serverVersion,
		CPUs:              execution.CPUs,
		MemoryMB:          execution.MemoryMB,
		NetworkMode:       execution.Network.Mode,
		NetworkPolicyHash: networkPolicyHash(execution.Network),
		EgressProxyImage:  proxyImage,
	}, nil
}

func (e Executor) resolveImage(ctx context.Context, docker, requested, platform string) (string, error) {
	image, err := e.inspectImage(ctx, docker, requested, platform)
	if err == nil {
		return image, nil
	}
	pullArgs := []string{"image", "pull", "--platform", platform, requested}
	if _, pullErr := run(ctx, docker, pullArgs, nil, nil); pullErr != nil {
		return "", fmt.Errorf("inspect failed (%v); pull failed: %w", err, pullErr)
	}
	image, err = e.inspectImage(ctx, docker, requested, platform)
	if err != nil {
		return "", fmt.Errorf("inspect pulled image: %w", err)
	}
	return image, nil
}

// Prepare resolves the image and daemon identity, then requires the caller to
// commit that identity before returning a value accepted by Run.
func (e Executor) Prepare(ctx context.Context, execution manifest.Execution, checkpoint IdentityCheckpoint) (*PreparedExecution, error) {
	if checkpoint == nil {
		return nil, errors.New("durable identity checkpoint callback is required")
	}
	identity, err := e.Resolve(ctx, execution)
	if err != nil {
		return nil, err
	}
	if err := checkpoint(ctx, identity); err != nil {
		return nil, fmt.Errorf("persist resolved executor identity before execution: %w", err)
	}
	return &PreparedExecution{execution: execution, identity: identity}, nil
}

// Restore reconstructs a prepared execution from a previously persisted
// identity. Callers must load identity from the durable checkpoint, not resolve
// a mutable image tag and substitute its current digest.
func Restore(identity Identity, execution manifest.Execution) (*PreparedExecution, error) {
	if !identity.Compatible(execution) {
		return nil, errors.New("saved executor identity is incompatible with execution policy")
	}
	return &PreparedExecution{execution: execution, identity: identity}, nil
}

func (e Executor) inspectImage(ctx context.Context, docker, requested, platform string) (string, error) {
	format := "{{json .RepoDigests}}|{{.Os}}/{{.Architecture}}"
	out, err := run(ctx, docker, []string{"image", "inspect", "--format", format, requested}, nil, nil)
	if err != nil {
		return "", err
	}
	line := strings.TrimSpace(string(out))
	parts := strings.SplitN(line, "|", 2)
	if len(parts) != 2 || parts[1] != platform {
		return "", fmt.Errorf("image platform does not match requested %s", platform)
	}
	var digests []string
	if err := jsonUnmarshal([]byte(parts[0]), &digests); err != nil {
		return "", fmt.Errorf("parse image repo digests: %w", err)
	}
	for _, ref := range digests {
		if digestPattern.MatchString(ref) {
			return ref, nil
		}
	}
	return "", errors.New("image has no immutable registry digest")
}

// Result contains the observed command outcome and at most MaxLogBytes of
// redacted combined stdout/stderr. A non-zero command exit is not an executor
// error; callers decide whether the check is required.
type Result struct {
	ContainerID string    `json:"container_id"`
	Identity    Identity  `json:"identity"`
	Argv        []string  `json:"argv"`
	StartedAt   time.Time `json:"started_at"`
	FinishedAt  time.Time `json:"finished_at"`
	ExitCode    int       `json:"exit_code"`
	TimedOut    bool      `json:"timed_out"`
	Canceled    bool      `json:"canceled"`
	Logs        string    `json:"logs"`
	LogsHash    string    `json:"logs_sha256"`
	Truncated   bool      `json:"logs_truncated"`
}

// Run starts exactly argv (without a shell), with an empty base environment,
// no network, CPU/memory/PID limits, a read-only root filesystem, and only the
// dedicated workspace mounted writable. Environment variables are explicitly
// supplied and secret-like names are refused.

func (e Executor) Run(ctx context.Context, workspace *Workspace, prepared *PreparedExecution, argv []string, env map[string]string) (result Result, retErr error) {
	if prepared == nil {
		return result, errors.New("resolved and checkpointed execution identity is required")
	}
	execution := prepared.execution
	identity := prepared.identity
	if err := validateExecution(execution); err != nil {
		return result, err
	}
	if !identity.Compatible(execution) {
		return result, errors.New("pinned executor identity is incompatible with requested execution")
	}
	if workspace == nil || workspace.path == "" {
		return result, errors.New("a prepared dedicated workspace is required")
	}
	if err := validateWorkspace(workspace.path); err != nil {
		return result, err
	}
	if err := validateArgv(argv); err != nil {
		return result, err
	}
	if err := validateEnvironment(env); err != nil {
		return result, err
	}

	docker := e.docker()
	clientVersion, serverVersion, err := engineVersions(ctx, docker)
	if err != nil {
		return result, fmt.Errorf("verify Docker Engine capability: %w", err)
	}
	if err := verifyResourceCapabilities(ctx, docker); err != nil {
		return result, err
	}
	if identity.DockerClient != clientVersion || identity.DockerServer != serverVersion {
		return result, errors.New("Docker client or server version changed since execution identity was pinned")
	}
	imageEnv, err := readImageEnvironment(ctx, docker, identity.Image)
	if err != nil {
		return result, err
	}
	invocationID := uuid.NewString()
	runID := e.RunID
	if runID == "" {
		runID = invocationID
	}
	if strings.ContainsAny(runID, " \t\r\n\x00") {
		return result, errors.New("executor run identity is invalid")
	}
	name := "altruforge-" + invocationID
	networkName := "none"
	workerEnv := cloneEnvironment(env)
	var egress *egressSession
	if execution.Network.Mode == "allowlist" {
		egress, err = e.startEgress(ctx, workspace, invocationID, identity, execution.Network)
		if err != nil {
			return result, fmt.Errorf("prepare allow-listed egress: %w", err)
		}
		networkName = egress.networkName
		for key, value := range egress.workerEnvironment() {
			workerEnv[key] = value
		}
	}
	createArgs := []string{
		"container", "create", "--name", name,
		"--label", "com.altruforge.managed=true",
		"--label", "com.altruforge.run=" + runID,
		"--label", "com.altruforge.invocation=" + invocationID,
		"--label", "com.altruforge.kind=worker",
		"--platform", identity.Platform,
		"--network", networkName,
		"--cpus", strconv.FormatFloat(identity.CPUs, 'f', -1, 64),
		"--memory", strconv.Itoa(identity.MemoryMB) + "m",
		"--pids-limit", "256",
		"--user", containerUser(),
		"--read-only", "--cap-drop", "ALL",
		"--security-opt", "no-new-privileges:true",
		"--tmpfs", "/tmp:rw,noexec,nosuid,size=64m",
		// Go's cold module and build caches exceed 400 MiB for this repository.
		// Keep scratch bounded but large enough for dependency-bearing builds.
		"--tmpfs", "/run/altruforge:rw,exec,nosuid,nodev,size=1g,mode=1777",
		"--mount", "type=bind,source=" + workspace.path + ",target=" + containerWorkDir,
		"--workdir", containerWorkDir,
		"--env", "HOME=/run/altruforge",
		"--env", "LANG=C.UTF-8",
		"--env", "TMPDIR=/run/altruforge",
		"--env", "GOTMPDIR=/run/altruforge",
		"--env", "GOCACHE=/run/altruforge/cache",
		"--env", "GOPATH=/run/altruforge/go",
		"--env", "GOMODCACHE=/run/altruforge/go/pkg/mod",
	}
	if _, hasImagePath := imageEnv["PATH"]; !hasImagePath {
		createArgs = append(createArgs, "--env", "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin")
	}
	for _, key := range sortedKeys(workerEnv) {
		createArgs = append(createArgs, "--env", key+"="+workerEnv[key])
	}
	createArgs = append(createArgs, "--entrypoint", argv[0], identity.Image)
	createArgs = append(createArgs, argv[1:]...)
	id := ""
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
		defer cancel()
		var err error
		if id != "" && !strings.ContainsAny(id, " \t\r\n") {
			_, err = run(cleanupCtx, docker, []string{"container", "rm", "--force", id}, nil, nil)
		} else {
			err = cleanupContainerByLabels(cleanupCtx, docker, runID, invocationID)
		}
		if err != nil {
			retErr = errors.Join(retErr, fmt.Errorf("remove owned worker container (termination not verified): %w", err))
		}
		if egress != nil {
			if err := egress.cleanup(cleanupCtx, docker); err != nil {
				retErr = errors.Join(retErr, fmt.Errorf("remove owned egress resources: %w", err))
			}
		}
	}()
	created, err := run(ctx, docker, createArgs, nil, nil)
	if err != nil {
		return result, fmt.Errorf("create worker container: %w", err)
	}
	id = strings.TrimSpace(string(created))
	if id == "" || strings.ContainsAny(id, " \t\r\n") {
		return result, errors.New("docker returned an invalid container ID")
	}
	if err := verifyContainerConfig(ctx, docker, id, workspace.path, identity, networkName, workerEnv, imageEnv); err != nil {
		return result, fmt.Errorf("verify worker isolation settings: %w", err)
	}

	result = Result{ContainerID: id, Identity: identity, Argv: redactArgv(argv, env), StartedAt: time.Now().UTC()}
	if _, err := run(ctx, docker, []string{"container", "start", id}, nil, nil); err != nil {
		result.FinishedAt = time.Now().UTC()
		result.TimedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)
		result.Canceled = errors.Is(ctx.Err(), context.Canceled)
		return result, fmt.Errorf("start worker container: %w", err)
	}
	waitOutput, waitErr := runContainerWait(ctx, docker, id)
	result.FinishedAt = time.Now().UTC()
	if waitErr != nil {
		result.TimedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)
		result.Canceled = errors.Is(ctx.Err(), context.Canceled)
		return result, fmt.Errorf("wait for worker container: %w", waitErr)
	}
	exitCode, err := strconv.Atoi(strings.TrimSpace(string(waitOutput)))
	if err != nil {
		return result, fmt.Errorf("parse worker exit code: %w", err)
	}
	result.ExitCode = exitCode
	maxLogs := e.maxLogBytes()
	logBuffer := &limitedBuffer{max: maxLogs + maxRedactionWindow(env)}
	_, err = run(ctx, docker, []string{"container", "logs", "--timestamps", id}, logBuffer, logBuffer)
	if err != nil {
		return result, fmt.Errorf("collect worker logs: %w", err)
	}
	logs := logBuffer.buf.Bytes()
	redacted := redactLogs(string(logs), env)
	if len(redacted) > maxLogs {
		redacted = redacted[:maxLogs]
		result.Truncated = true
	}
	if logBuffer.truncated {
		result.Truncated = true
	}
	result.Logs = redacted
	hash := sha256.Sum256([]byte(redacted))
	result.LogsHash = fmt.Sprintf("%x", hash[:])
	return result, nil
}

// Compatible reports whether a saved identity is exactly compatible with the
// current execution policy. It intentionally does not accept tags or defaults.
func (i Identity) Compatible(execution manifest.Execution) bool {
	return validateExecution(execution) == nil &&
		digestPattern.MatchString(i.Image) && i.ImageDigest == i.Image[strings.LastIndex(i.Image, "@")+1:] &&
		i.DockerClient != "" && i.DockerServer != "" &&
		i.Platform == execution.Platform && i.CPUs == execution.CPUs && i.MemoryMB == execution.MemoryMB &&
		i.NetworkMode == execution.Network.Mode && i.NetworkPolicyHash == networkPolicyHash(execution.Network) &&
		(execution.Network.Mode == "deny" && i.EgressProxyImage == "" || execution.Network.Mode == "allowlist" && digestPattern.MatchString(i.EgressProxyImage))
}

func validateExecution(execution manifest.Execution) error {
	if execution.Backend != "docker" || !imageRef.MatchString(execution.Image) {
		return errors.New("unsupported or incomplete executor configuration")
	}
	if execution.Platform != "linux/amd64" && execution.Platform != "linux/arm64" {
		return fmt.Errorf("unsupported Linux execution platform %q", execution.Platform)
	}
	if execution.CPUs <= 0 || math.IsNaN(execution.CPUs) || math.IsInf(execution.CPUs, 0) || execution.CPUs > 1024 || math.Round(execution.CPUs*1e9) < 1 || execution.MemoryMB < 256 || execution.MemoryMB > 1<<20 {
		return errors.New("CPU and memory limits must be positive and memory must be at least 256 MiB")
	}
	if execution.Network.Mode != "deny" && execution.Network.Mode != "allowlist" {
		return fmt.Errorf("unsupported network policy %q", execution.Network.Mode)
	}
	if execution.Network.Mode == "deny" && len(execution.Network.AllowHosts) != 0 {
		return errors.New("network deny policy must not declare allow_hosts")
	}
	if execution.Network.Mode == "allowlist" {
		if len(execution.Network.AllowHosts) == 0 || len(execution.Network.AllowHosts) > 64 {
			return errors.New("network allowlist must contain between 1 and 64 hosts")
		}
		seen := make(map[string]bool, len(execution.Network.AllowHosts))
		for _, host := range execution.Network.AllowHosts {
			canonical, _, _, err := parseAllowHost(host)
			if err != nil {
				return fmt.Errorf("invalid allow-listed host %q: %w", host, err)
			}
			if seen[canonical] {
				return fmt.Errorf("duplicate allow-listed host %q", host)
			}
			seen[canonical] = true
		}
	}
	return nil
}

func engineVersions(ctx context.Context, docker string) (string, string, error) {
	out, err := run(ctx, docker, []string{"version", "--format", "{{.Client.Version}}|{{.Server.Version}}"}, nil, nil)
	if err != nil {
		return "", "", err
	}
	parts := strings.SplitN(strings.TrimSpace(string(out)), "|", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", errors.New("Docker client and server versions are required")
	}
	return parts[0], parts[1], nil
}

func verifyResourceCapabilities(ctx context.Context, docker string) error {
	out, err := run(ctx, docker, []string{"info", "--format", "{{json .}}"}, nil, nil)
	if err != nil {
		return fmt.Errorf("inspect Docker resource capabilities: %w", err)
	}
	var info struct {
		MemoryLimit bool `json:"MemoryLimit"`
		CPUQuota    bool `json:"CpuCfsQuota"`
		PidsLimit   bool `json:"PidsLimit"`
	}
	if err := json.Unmarshal(out, &info); err != nil {
		return fmt.Errorf("parse Docker resource capabilities: %w", err)
	}
	if !info.MemoryLimit || !info.CPUQuota || !info.PidsLimit {
		return fmt.Errorf("Docker Engine lacks enforceable resource limits (memory=%t cpu_quota=%t pids=%t)", info.MemoryLimit, info.CPUQuota, info.PidsLimit)
	}
	return nil
}

// CheckCapabilities verifies that the current Docker Engine exposes the
// resource controls required by worker containers without pulling or running
// a project image.
func (e Executor) CheckCapabilities(ctx context.Context) error {
	docker := e.docker()
	if _, _, err := engineVersions(ctx, docker); err != nil {
		return fmt.Errorf("verify Docker Engine: %w", err)
	}
	return verifyResourceCapabilities(ctx, docker)
}

func cleanupContainerByLabels(ctx context.Context, docker, runID, invocationID string) error {
	args := []string{"container", "ls", "--all", "--quiet", "--filter", "label=com.altruforge.managed=true", "--filter", "label=com.altruforge.run=" + runID, "--filter", "label=com.altruforge.invocation=" + invocationID, "--filter", "label=com.altruforge.kind=worker"}
	out, err := run(ctx, docker, args, nil, nil)
	if err != nil {
		return err
	}
	ids := strings.Fields(string(out))
	if len(ids) == 0 {
		return nil
	}
	if len(ids) != 1 {
		return errors.New("multiple containers carry the invocation's unique ownership label")
	}
	label, err := run(ctx, docker, []string{"container", "inspect", "--format", "{{index .Config.Labels \"com.altruforge.managed\"}}|{{index .Config.Labels \"com.altruforge.run\"}}|{{index .Config.Labels \"com.altruforge.invocation\"}}|{{index .Config.Labels \"com.altruforge.kind\"}}", ids[0]}, nil, nil)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(label)) != "true|"+runID+"|"+invocationID+"|worker" {
		return errors.New("container ownership label does not match this invocation")
	}
	_, err = run(ctx, docker, []string{"container", "rm", "--force", ids[0]}, nil, nil)
	return err
}

// CleanupRun removes only worker containers explicitly labelled as managed by
// this durable run. It is called by recovery after acquiring the local runtime
// lock, when no live owner can still be using those containers.
func (e Executor) CleanupRun(ctx context.Context, runID string) error {
	if runID == "" || strings.ContainsAny(runID, " \t\r\n\x00") {
		return errors.New("executor run identity is invalid")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	docker := e.docker()
	args := []string{
		"container", "ls", "--all", "--quiet",
		"--filter", "label=com.altruforge.managed=true",
		"--filter", "label=com.altruforge.run=" + runID,
		"--filter", "label=com.altruforge.kind=worker",
	}
	out, err := run(ctx, docker, args, nil, nil)
	if err != nil {
		return fmt.Errorf("list interrupted worker containers: %w", err)
	}
	for _, id := range strings.Fields(string(out)) {
		if strings.ContainsAny(id, " \t\r\n") {
			return errors.New("Docker returned an invalid worker container ID")
		}
		labels, inspectErr := run(ctx, docker, []string{
			"container", "inspect", "--format",
			"{{index .Config.Labels \"com.altruforge.managed\"}}|{{index .Config.Labels \"com.altruforge.run\"}}|{{index .Config.Labels \"com.altruforge.kind\"}}",
			id,
		}, nil, nil)
		if inspectErr != nil {
			return fmt.Errorf("verify interrupted worker ownership: %w", inspectErr)
		}
		if strings.TrimSpace(string(labels)) != "true|"+runID+"|worker" {
			return errors.New("interrupted worker ownership labels do not match the durable run")
		}
		if _, err = run(ctx, docker, []string{"container", "rm", "--force", id}, nil, nil); err != nil {
			return fmt.Errorf("terminate interrupted worker container: %w", err)
		}
	}
	out, err = run(ctx, docker, args, nil, nil)
	if err != nil {
		return fmt.Errorf("confirm interrupted worker cleanup: %w", err)
	}
	if len(strings.Fields(string(out))) != 0 {
		return errors.New("managed worker containers remain after recovery cleanup")
	}
	return nil
}

func verifyContainerConfig(ctx context.Context, docker, id, workspace string, identity Identity, networkName string, env, imageEnv map[string]string) error {
	format := "{{json .}}"
	out, err := run(ctx, docker, []string{"container", "inspect", "--format", format, id}, nil, nil)
	if err != nil {
		return err
	}
	var inspected struct {
		HostConfig struct {
			NetworkMode  string            `json:"NetworkMode"`
			NanoCPUs     int64             `json:"NanoCpus"`
			Memory       int64             `json:"Memory"`
			PidsLimit    int64             `json:"PidsLimit"`
			ReadonlyRoot bool              `json:"ReadonlyRootfs"`
			CapDrop      []string          `json:"CapDrop"`
			SecurityOpts []string          `json:"SecurityOpt"`
			Tmpfs        map[string]string `json:"Tmpfs"`
			DNS          []string          `json:"Dns"`
		} `json:"HostConfig"`
		Mounts []struct {
			Type        string `json:"Type"`
			Source      string `json:"Source"`
			Destination string `json:"Destination"`
			RW          bool   `json:"RW"`
		} `json:"Mounts"`
		Config struct {
			Env []string `json:"Env"`
		} `json:"Config"`
		NetworkSettings struct {
			Networks map[string]struct {
				NetworkID string `json:"NetworkID"`
				Gateway   string `json:"Gateway"`
				IPAddress string `json:"IPAddress"`
			} `json:"Networks"`
		} `json:"NetworkSettings"`
	}
	if err := json.Unmarshal(out, &inspected); err != nil {
		return fmt.Errorf("parse worker inspection: %w", err)
	}
	config := inspected.HostConfig
	mounts := inspected.Mounts
	workerEnv := inspected.Config.Env
	networks := inspected.NetworkSettings.Networks
	if networkName == "none" {
		none, ok := networks["none"]
		if len(networks) != 1 || !ok || none.NetworkID != "" || none.Gateway != "" || none.IPAddress != "" {
			return errors.New("worker has an unexpected network attachment under the deny policy")
		}
	} else {
		attachment, ok := networks[networkName]
		// A newly created container has not joined its configured network yet.
		// The pinned name and the separately inspected internal network are
		// verified here; Docker populates endpoint fields only after start.
		if len(networks) != 1 || !ok || attachment.NetworkID != "" || attachment.IPAddress != "" || attachment.Gateway != "" {
			return errors.New("worker network attachments do not match the isolated egress policy")
		}
	}
	wantCPUs := int64(math.Round(identity.CPUs * 1e9))
	wantMemory := int64(identity.MemoryMB) * 1024 * 1024
	if config.NetworkMode != networkName || config.NanoCPUs != wantCPUs || config.Memory != wantMemory || config.PidsLimit != 256 || !config.ReadonlyRoot {
		return errors.New("Docker did not apply the requested network, CPU, memory, PID, or read-only-root setting")
	}
	if !contains(config.CapDrop, "ALL") || !contains(config.SecurityOpts, "no-new-privileges:true") || !strings.Contains(config.Tmpfs["/tmp"], "noexec") || !strings.Contains(config.Tmpfs["/tmp"], "nosuid") || !strings.Contains(config.Tmpfs["/run/altruforge"], "exec") || !strings.Contains(config.Tmpfs["/run/altruforge"], "nosuid") || !strings.Contains(config.Tmpfs["/run/altruforge"], "nodev") {
		return errors.New("Docker did not apply the requested privilege or temporary-filesystem restrictions")
	}
	if len(mounts) != 1 || mounts[0].Type != "bind" || mounts[0].Destination != containerWorkDir || !mounts[0].RW || !samePath(mounts[0].Source, workspace) {
		return errors.New("worker does not have exactly the dedicated workspace as its only host bind mount")
	}
	wantEnv := make(map[string]string, len(imageEnv)+len(env)+8)
	for key, value := range imageEnv {
		wantEnv[key] = value
	}
	wantEnv["HOME"] = "/run/altruforge"
	wantEnv["LANG"] = "C.UTF-8"
	wantEnv["TMPDIR"] = "/run/altruforge"
	wantEnv["GOTMPDIR"] = "/run/altruforge"
	wantEnv["GOCACHE"] = "/run/altruforge/cache"
	wantEnv["GOPATH"] = "/run/altruforge/go"
	wantEnv["GOMODCACHE"] = "/run/altruforge/go/pkg/mod"
	if _, hasImagePath := wantEnv["PATH"]; !hasImagePath {
		wantEnv["PATH"] = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	}
	for key, value := range env {
		wantEnv[key] = value
	}
	actualEnv := make(map[string]string, len(workerEnv))
	for _, entry := range workerEnv {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			return errors.New("worker environment contains malformed or duplicate variables")
		}
		if _, exists := actualEnv[key]; exists {
			return errors.New("worker environment contains malformed or duplicate variables")
		}
		actualEnv[key] = value
	}
	if len(actualEnv) != len(wantEnv) {
		return errors.New("worker environment differs from the filtered environment")
	}
	for key, value := range actualEnv {
		if expected, ok := wantEnv[key]; !ok || expected != value {
			return errors.New("worker environment contains an undeclared variable")
		}
	}
	return nil
}

func readImageEnvironment(ctx context.Context, docker, image string) (map[string]string, error) {
	out, err := run(ctx, docker, []string{"image", "inspect", "--format", "{{json .Config.Env}}", image}, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("inspect pinned image environment: %w", err)
	}
	var entries []string
	if err := json.Unmarshal(out, &entries); err != nil {
		return nil, fmt.Errorf("parse pinned image environment: %w", err)
	}
	env := make(map[string]string, len(entries))
	for _, entry := range entries {
		key, value, ok := strings.Cut(entry, "=")
		if !ok || !envNamePattern.MatchString(key) || secretName.MatchString(key) || imageRestrictedEnvName(key) {
			return nil, errors.New("pinned image declares an invalid or sensitive environment variable")
		}
		if _, exists := env[key]; exists {
			return nil, fmt.Errorf("pinned image declares duplicate environment variable %q", key)
		}
		env[key] = value
	}
	return env, nil
}

func imageRestrictedEnvName(name string) bool {
	switch strings.ToUpper(name) {
	case "DOCKER_HOST", "DOCKER_CONFIG", "DOCKER_CERT_PATH", "SSH_AUTH_SOCK",
		"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY":
		return true
	default:
		return false
	}
}

func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func restrictedEnvName(name string) bool {
	name = strings.ToUpper(name)
	switch name {
	case "DOCKER_HOST", "DOCKER_CONFIG", "DOCKER_CERT_PATH", "SSH_AUTH_SOCK", "HOME", "PATH", "LANG", "TMPDIR", "GOTMPDIR", "GOCACHE", "GOPATH", "GOMODCACHE",
		"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY":
		return true
	default:
		return false
	}
}

func samePath(a, b string) bool {
	if os.PathSeparator == '\\' {
		return strings.EqualFold(normalizeWindowsMountPath(a), normalizeWindowsMountPath(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func normalizeWindowsMountPath(path string) string {
	path = strings.ReplaceAll(path, "/", `\`)
	lower := strings.ToLower(path)
	for _, prefix := range []string{`\mnt\`, `\run\desktop\mnt\host\`} {
		if strings.HasPrefix(lower, prefix) && len(path) > len(prefix) && path[len(prefix)] >= 'a' && path[len(prefix)] <= 'z' {
			drive := path[len(prefix)]
			rest := path[len(prefix)+1:]
			if strings.HasPrefix(rest, `\`) {
				path = string(drive) + ":" + rest
			}
			break
		}
	}
	return filepath.Clean(path)
}

func validateWorkspace(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return fmt.Errorf("resolve workspace: %w", err)
	}
	if filepath.Clean(abs) != filepath.Clean(resolved) {
		return errors.New("workspace path must not resolve through a symlink")
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("workspace is not a directory")
	}
	if strings.ContainsAny(resolved, ",\x00") {
		return errors.New("workspace path contains unsupported Docker mount syntax")
	}
	return nil
}

func validateArgv(argv []string) error {
	if len(argv) == 0 || len(argv) > 128 {
		return errors.New("command argv must contain between 1 and 128 arguments")
	}
	total := 0
	for _, arg := range argv {
		if arg == "" || strings.ContainsRune(arg, '\x00') {
			return errors.New("command argv contains an empty or invalid argument")
		}
		if len(arg) > 32<<10 {
			return errors.New("command argument exceeds 32 KiB")
		}
		total += len(arg)
		if total > 1<<20 {
			return errors.New("command argv exceeds 1 MiB")
		}
	}
	return nil
}

func validateEnvironment(env map[string]string) error {
	if len(env) > 64 {
		return errors.New("too many worker environment variables")
	}
	total := 0
	for key, value := range env {
		if !envNamePattern.MatchString(key) || secretName.MatchString(key) || restrictedEnvName(key) {
			return fmt.Errorf("refusing unsafe or secret-like environment variable %q", key)
		}
		if strings.ContainsRune(value, '\x00') || len(value) > 32<<10 {
			return fmt.Errorf("environment value for %q is invalid or too large", key)
		}
		total += len(key) + len(value)
		if total > 1<<20 {
			return errors.New("worker environment exceeds 1 MiB")
		}
	}
	return nil
}

func redactLogs(logs string, env map[string]string) string {
	logs = redactPattern.ReplaceAllString(logs, "$1[REDACTED]")
	logs = knownSecret.ReplaceAllString(logs, "[REDACTED]")
	for _, value := range env {
		if value != "" {
			logs = strings.ReplaceAll(logs, value, "[REDACTED]")
		}
	}
	return logs
}

func redactArgv(argv []string, env map[string]string) []string {
	redacted := make([]string, len(argv))
	redactNext := false
	for i, arg := range argv {
		if redactNext {
			redacted[i] = "[REDACTED]"
			redactNext = false
			continue
		}
		redacted[i] = redactLogs(arg, env)
		redactNext = secretArgFlag.MatchString(arg)
	}
	return redacted
}

func maxRedactionWindow(env map[string]string) int {
	max := 64 << 10
	for _, value := range env {
		if len(value) > max {
			max = len(value)
		}
	}
	return max
}

func (e Executor) docker() string {
	if e.Docker != "" {
		return e.Docker
	}
	return "docker"
}

func (e Executor) maxLogBytes() int {
	if e.MaxLogBytes <= 0 || e.MaxLogBytes > 16<<20 {
		return defaultMaxLogBytes
	}
	return e.MaxLogBytes
}

func run(ctx context.Context, binary string, args []string, stdout io.Writer, stderr io.Writer) ([]byte, error) {
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.WaitDelay = commandWaitDelay
	var output bytes.Buffer
	var errorOutput bytes.Buffer
	if stdout == nil {
		cmd.Stdout = &output
	} else {
		cmd.Stdout = stdout
	}
	if stderr == nil {
		if stdout == nil {
			cmd.Stderr = &errorOutput
		} else {
			cmd.Stderr = stdout
		}
	} else {
		cmd.Stderr = stderr
	}
	if err := cmd.Run(); err != nil {
		if stdout == nil && stderr == nil {
			combined := make([]byte, 0, output.Len()+errorOutput.Len())
			combined = append(combined, output.Bytes()...)
			combined = append(combined, errorOutput.Bytes()...)
			return combined, err
		}
		return output.Bytes(), err
	}
	return output.Bytes(), nil
}

// runContainerWait bounds pipe draining because some Docker CLI transports
// leave a descendant holding the inherited output descriptor after the CLI
// has exited. The wait result is usable only when the CLI itself succeeded and
// emitted a complete integer status (validated by the caller).
func runContainerWait(ctx context.Context, docker, id string) ([]byte, error) {
	waitCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	result := make(chan commandResult, 1)
	go func() {
		cmd := exec.CommandContext(waitCtx, docker, "container", "wait", id)
		cmd.WaitDelay = commandWaitDelay
		var output bytes.Buffer
		cmd.Stdout = &output
		cmd.Stderr = &output
		err := cmd.Run()
		result <- commandResult{output: output.Bytes(), err: err}
	}()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case waited := <-result:
			if waited.err == nil {
				if _, err := strconv.Atoi(strings.TrimSpace(string(waited.output))); err == nil {
					return waited.output, nil
				}
			}
			if err := ctx.Err(); err != nil {
				return waited.output, err
			}
			state, err := inspectContainerState(ctx, docker, id)
			if err == nil && state.status == "exited" {
				return []byte(strconv.Itoa(state.exitCode)), nil
			}
			if waited.err != nil {
				return waited.output, waited.err
			}
		case <-ticker.C:
			state, err := inspectContainerState(ctx, docker, id)
			if err != nil || state.status != "exited" {
				continue
			}
			cancel()
			return []byte(strconv.Itoa(state.exitCode)), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

type commandResult struct {
	output []byte
	err    error
}

type containerState struct {
	status   string
	exitCode int
}

func inspectContainerState(ctx context.Context, docker, id string) (containerState, error) {
	output, err := run(ctx, docker, []string{"container", "inspect", "--format", "{{json .State}}", id}, nil, nil)
	if err != nil {
		return containerState{}, err
	}
	var state struct {
		Status   string `json:"Status"`
		ExitCode int    `json:"ExitCode"`
	}
	if err := json.Unmarshal(output, &state); err != nil {
		return containerState{}, fmt.Errorf("parse worker state: %w", err)
	}
	if state.Status == "" {
		return containerState{}, errors.New("Docker returned an empty worker state")
	}
	return containerState{status: state.Status, exitCode: state.ExitCode}, nil
}

type limitedBuffer struct {
	buf       bytes.Buffer
	max       int
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.max <= b.buf.Len() {
		return len(p), nil
	}
	remaining := b.max - b.buf.Len()
	if len(p) > remaining {
		_, _ = b.buf.Write(p[:remaining])
		b.truncated = true
	} else {
		_, _ = b.buf.Write(p)
	}
	return len(p), nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	// Environment ordering is not semantically significant, but stable CLI
	// arguments keep diagnostics and tests deterministic.
	sort.Strings(keys)
	return keys
}

var jsonUnmarshal = func(data []byte, v any) error { return json.Unmarshal(data, v) }

var envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
