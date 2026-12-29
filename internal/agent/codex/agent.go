package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

const SupportedCLIVersion = "0.171.0"

// Compatibility is intentionally an explicit release allowlist. A newer CLI
// is unsupported until its required capability boundaries have evidence.
var supportedCLIVersions = map[string]struct{}{
	SupportedCLIVersion: {},
}

// IsSupportedCLIVersion reports whether the adapter has qualified this exact
// Codex CLI release. It does not accept ranges or infer compatibility.
func IsSupportedCLIVersion(version string) bool {
	_, ok := supportedCLIVersions[version]
	return ok
}

var (
	ErrAuthentication = errors.New("Codex authentication failed")
	ErrQuota          = errors.New("Codex usage quota exhausted")
	ErrUnsupported    = errors.New("unsupported Codex version or protocol capability")
	ErrProcess        = errors.New("Codex app-server process failed")
	threadIDPattern   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

type EventKind string

const (
	Message          EventKind = "message"
	MessageCompleted EventKind = "message_completed"
	Finished         EventKind = "finished"
	Interrupted      EventKind = "interrupted"
)

type Event struct {
	Kind     EventKind
	Text     string
	ThreadID string
	TurnID   string
	ItemID   string
	Phase    string
}

type Session struct {
	ThreadID string `json:"thread_id"`
}

type Request struct {
	RunID   string
	WorkDir string
	Prompt  string
	Resume  *Session
	Budget  time.Duration
	Model   string
	// OutputSchema constrains the provider's final assistant message when the
	// pinned app-server supports structured output. It does not replace local
	// validation of that message.
	OutputSchema json.RawMessage
}

type CheckpointWriter interface {
	// Save must commit the opaque, non-secret provider thread reference durably.
	Save(context.Context, string, Session, string) error
}

type sessionStarter interface {
	BeginSession(context.Context, string) error
	CompleteSession(context.Context, string) error
}

type Agent struct {
	Binary       string
	Checkpoints  CheckpointWriter
	VersionCheck func(context.Context, string) (string, error)
	StartServer  func(context.Context, string, string) (client, func(), error)
}

// VerifyProfile checks the permission profile reported by a real app-server
// thread/start without starting a model turn.
func (a *Agent) VerifyProfile(ctx context.Context, workDir string) error {
	if workDir == "" {
		return errors.New("working directory is required to verify the Codex permission profile")
	}
	bin := a.Binary
	if bin == "" {
		bin = "codex"
	}
	check := a.VersionCheck
	if check == nil {
		check = codexVersion
	}
	version, err := check(ctx, bin)
	if err != nil {
		return fmt.Errorf("check Codex version: %w", err)
	}
	if !IsSupportedCLIVersion(version) {
		return fmt.Errorf("%w: got %q, require %q", ErrUnsupported, version, SupportedCLIVersion)
	}
	starter := a.StartServer
	if starter == nil {
		starter = startServer
	}
	w, closeServer, err := starter(ctx, bin, workDir)
	if err != nil {
		return err
	}
	defer closeServer()
	if _, err = w.call(ctx, "initialize", map[string]any{"clientInfo": map[string]string{"name": "altruforge-doctor", "title": "Altruforge doctor", "version": "0.1.0"}}); err != nil {
		return err
	}
	if err = w.send(map[string]any{"method": "initialized", "params": map[string]any{}}); err != nil {
		return err
	}
	profile, err := w.call(ctx, "thread/start", map[string]any{"cwd": workDir, "approvalPolicy": "never"})
	if err != nil {
		return err
	}
	return requireProfile(profile)
}

// Run starts/resumes one Codex turn. The provider thread ID is checkpointed
// before starting a turn; provider authentication remains in Codex-owned storage.
func (a *Agent) Run(ctx context.Context, req Request, emit func(Event)) (Session, error) {
	if req.RunID == "" || req.WorkDir == "" || req.Prompt == "" || req.Budget <= 0 || a.Checkpoints == nil {
		return Session{}, errors.New("run ID, workspace, prompt, positive budget, and checkpoint writer are required")
	}
	bin := a.Binary
	if bin == "" {
		bin = "codex"
	}
	ctx, cancel := context.WithTimeout(ctx, req.Budget)
	defer cancel()
	check := a.VersionCheck
	if check == nil {
		check = codexVersion
	}
	v, err := check(ctx, bin)
	if err != nil {
		return Session{}, fmt.Errorf("check Codex version: %w", err)
	}
	if !IsSupportedCLIVersion(v) {
		return Session{}, fmt.Errorf("%w: got %q, require %q", ErrUnsupported, v, SupportedCLIVersion)
	}
	starter := a.StartServer
	if starter == nil {
		starter = startServer
	}
	w, closeServer, err := starter(ctx, bin, req.WorkDir)
	if err != nil {
		return Session{}, err
	}
	defer closeServer()
	if _, err = w.call(ctx, "initialize", map[string]any{"clientInfo": map[string]string{"name": "altruforge", "title": "Altruforge", "version": "0.1.0"}}); err != nil {
		return Session{}, err
	}
	if err = w.send(map[string]any{"method": "initialized", "params": map[string]any{}}); err != nil {
		return Session{}, err
	}
	var session Session
	var profileRaw json.RawMessage
	if req.Resume != nil {
		session = *req.Resume
		if !threadIDPattern.MatchString(session.ThreadID) {
			return Session{}, errors.New("invalid persisted Codex thread reference")
		}
		profileRaw, err = w.call(ctx, "thread/resume", map[string]any{"threadId": session.ThreadID, "excludeTurns": true, "approvalPolicy": "never"})
	} else {
		if starter, ok := a.Checkpoints.(sessionStarter); ok {
			if err = starter.BeginSession(ctx, req.RunID); err != nil {
				return Session{}, fmt.Errorf("persist Codex thread-start intent: %w", err)
			}
		}
		// The strict profile is provisioned and owned by the user's Codex
		// configuration. Never override it with a weaker per-thread sandbox.
		params := map[string]any{"cwd": req.WorkDir, "approvalPolicy": "never"}
		if req.Model != "" {
			params["model"] = req.Model
		}
		profileRaw, err = w.call(ctx, "thread/start", params)
		if err == nil {
			var result struct {
				Thread struct {
					ID string `json:"id"`
				} `json:"thread"`
			}
			err = json.Unmarshal(profileRaw, &result)
			if err == nil {
				session.ThreadID = result.Thread.ID
				if !threadIDPattern.MatchString(session.ThreadID) {
					err = ErrUnsupported
				}
			}
		}
	}
	if err != nil {
		return Session{}, err
	}
	if err = a.Checkpoints.Save(ctx, req.RunID, session, "session"); err != nil {
		return Session{}, fmt.Errorf("persist Codex session reference: %w", err)
	}
	if req.Resume == nil {
		if starter, ok := a.Checkpoints.(sessionStarter); ok {
			if err = starter.CompleteSession(ctx, req.RunID); err != nil {
				return Session{}, fmt.Errorf("complete Codex thread-start record: %w", err)
			}
		}
	}
	if err = requireProfile(profileRaw); err != nil {
		return session, err
	}
	var start json.RawMessage
	turnParams := map[string]any{"threadId": session.ThreadID, "input": []map[string]string{{"type": "text", "text": req.Prompt}}}
	if len(req.OutputSchema) > 0 {
		if !json.Valid(req.OutputSchema) {
			return session, errors.New("invalid Codex final-message output schema")
		}
		turnParams["outputSchema"] = req.OutputSchema
	}
	start, err = w.call(ctx, "turn/start", turnParams)
	if err != nil {
		return session, err
	}
	var started struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	if json.Unmarshal(start, &started) != nil || started.Turn.ID == "" {
		return session, ErrUnsupported
	}
	turnID := started.Turn.ID
	interruptSent := false
	for {
		select {
		case <-ctx.Done():
			if !interruptSent {
				if e := a.Checkpoints.Save(context.Background(), req.RunID, session, "interrupt_requested"); e != nil {
					return session, fmt.Errorf("persist interruption intent: %w", e)
				}
				interruptSent = true
				interruptCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
				_, _ = w.call(interruptCtx, "turn/interrupt", map[string]any{"threadId": session.ThreadID, "turnId": turnID})
				for {
					select {
					case m := <-w.notifications():
						if m.Method != "turn/completed" {
							continue
						}
						var p struct {
							ThreadID string `json:"threadId"`
							Turn     struct {
								ID     string `json:"id"`
								Status string `json:"status"`
							} `json:"turn"`
						}
						if json.Unmarshal(m.Params, &p) == nil && p.ThreadID == session.ThreadID && p.Turn.ID == turnID && p.Turn.Status == "interrupted" {
							_ = a.Checkpoints.Save(context.Background(), req.RunID, session, "interrupted")
						}
						stop()
						return session, ctx.Err()
					case <-interruptCtx.Done():
						stop()
						return session, ctx.Err()
					case <-w.failures():
						stop()
						return session, ctx.Err()
					}
				}
			}
			return session, ctx.Err()
		case err := <-w.failures():
			if err == nil {
				err = ErrProcess
			}
			return session, fmt.Errorf("%w: %v", ErrProcess, err)
		case m := <-w.notifications():
			if m.Method == "item/agentMessage/delta" {
				var p struct {
					Delta string `json:"delta"`
				}
				if json.Unmarshal(m.Params, &p) != nil {
					return session, errors.New("malformed Codex message event")
				}
				if emit != nil && p.Delta != "" {
					emit(Event{Kind: Message, Text: p.Delta})
				}
			}
			if m.Method == "item/completed" {
				var p struct {
					ThreadID string `json:"threadId"`
					TurnID   string `json:"turnId"`
					Item     struct {
						ID    string `json:"id"`
						Type  string `json:"type"`
						Phase string `json:"phase"`
						Text  string `json:"text"`
					} `json:"item"`
				}
				if json.Unmarshal(m.Params, &p) != nil {
					return session, errors.New("malformed Codex completed-item event")
				}
				if p.ThreadID == session.ThreadID && p.TurnID == turnID && p.Item.Type == "agentMessage" {
					if p.Item.ID == "" || p.Item.Phase == "" {
						return session, errors.New("Codex completed assistant item omitted identity or phase")
					}
					if emit != nil {
						emit(Event{
							Kind: MessageCompleted, Text: p.Item.Text,
							ThreadID: p.ThreadID, TurnID: p.TurnID,
							ItemID: p.Item.ID, Phase: p.Item.Phase,
						})
					}
				}
			}
			if m.Method != "turn/completed" {
				continue
			}
			var p struct {
				ThreadID string `json:"threadId"`
				Turn     struct {
					ID     string `json:"id"`
					Status string `json:"status"`
				} `json:"turn"`
			}
			if json.Unmarshal(m.Params, &p) != nil || p.ThreadID != session.ThreadID || p.Turn.ID != turnID {
				return session, errors.New("malformed or mismatched Codex completion event")
			}
			switch p.Turn.Status {
			case "completed":
				if emit != nil {
					emit(Event{Kind: Finished})
				}
				return session, nil
			case "interrupted":
				if emit != nil {
					emit(Event{Kind: Interrupted})
				}
				return session, context.Canceled
			default:
				return session, fmt.Errorf("Codex turn ended without success (status %q)", p.Turn.Status)
			}
		}
	}
}

func startServer(_ context.Context, bin, dir string) (client, func(), error) {
	// The parent run context must not kill the process before we can send the
	// app-server turn/interrupt request. closeServer owns final termination.
	cmd := exec.Command(bin, "app-server", "--listen", "stdio://")
	cmd.Dir = dir
	// Keep provider-owned auth available to its trusted client but exclude
	// unrelated secrets from the process environment. No auth material is read.
	cmd.Env = filteredEnvironment()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("%w: could not start", ErrProcess)
	}
	w := newWire(stdin, stdout)
	close := func() {
		_ = stdin.Close()
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}
	return w, close, nil
}

func codexVersion(ctx context.Context, bin string) (string, error) {
	out, err := exec.CommandContext(ctx, bin, "--version").Output()
	if err != nil {
		return "", fmt.Errorf("Codex version command failed")
	}
	fields := strings.Fields(string(out))
	if len(fields) != 2 || fields[0] != "codex-cli" {
		return "", ErrUnsupported
	}
	return fields[1], nil
}

func filteredEnvironment() []string {
	// MXC requires nonempty host SystemDrive and LOCALAPPDATA, even when the
	// tool's shell environment uses the strict core inheritance policy.
	allowed := map[string]bool{"PATH": true, "HOME": true, "USERPROFILE": true, "APPDATA": true, "LOCALAPPDATA": true, "SYSTEMDRIVE": true, "SYSTEMROOT": true, "WINDIR": true, "TEMP": true, "TMP": true, "TMPDIR": true, "LANG": true, "LC_ALL": true, "CODEX_HOME": true}
	var out []string
	for _, entry := range os.Environ() {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		upper := strings.ToUpper(key)
		if allowed[upper] || strings.HasPrefix(upper, "LC_") {
			out = append(out, entry)
		}
	}
	return out
}

func requireProfile(raw json.RawMessage) error {
	var result struct {
		ActivePermissionProfile *struct {
			ID string `json:"id"`
		} `json:"activePermissionProfile"`
	}
	if json.Unmarshal(raw, &result) != nil || result.ActivePermissionProfile == nil || result.ActivePermissionProfile.ID != "workspace-only" {
		return fmt.Errorf("%w: required workspace-only permission profile is not active", ErrUnsupported)
	}
	return nil
}
