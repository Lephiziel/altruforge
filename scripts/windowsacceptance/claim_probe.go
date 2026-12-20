package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"time"

	forgegithub "github.com/Lephiziel/altruforge/internal/forge/github"
)

type claimProbeRunner struct {
	report *report
	name   string
}

func (p claimProbeRunner) RunInput(ctx context.Context, binary string, input []byte, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.WaitDelay = 2 * time.Second
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	out, stderr := newCapture(), newCapture()
	cmd.Stdout, cmd.Stderr = out, stderr
	started := time.Now()
	err := cmd.Run()
	code := 0
	if err != nil {
		code = -1
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		}
	}
	argv := []string{binary}
	for _, arg := range args {
		argv = append(argv, redact(arg))
	}
	p.report.Checks = append(p.report.Checks, observation{Name: p.name, Argv: argv, Exit: code,
		Milliseconds: time.Since(started).Milliseconds(), TimedOut: ctx.Err() != nil,
		StdoutSHA: out.sum(), StderrSHA: stderr.sum()})
	fmt.Printf("%s: exit=%d timeout=%t\n", p.name, code, ctx.Err() != nil)
	return []byte(out.value()), err
}

// The POST supplies an object instead of GitHub's string body. That field must
// arrive and fail type validation with HTTP 422,
// without creating a comment, lease or workflow event; no model is involved.
func probeClaimAPI(r *report) bool {
	for _, probe := range []struct {
		name, method, target, input string
		status                      int
	}{
		{"claim comment lookup control", "GET", "https://api.github.com/repos/SkinyFlash/test/issues/4/comments?per_page=100&page=1", "", 200},
		{"claim JSON input rejection control", "POST", "https://api.github.com/repos/SkinyFlash/test/issues/4/comments", `{"body":{}}`, 422},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		var body io.Reader
		if probe.input != "" {
			body = bytes.NewBufferString(probe.input)
		}
		req, err := http.NewRequestWithContext(ctx, probe.method, probe.target, body)
		if err != nil {
			cancel()
			return false
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		client := forgegithub.APIClient(claimProbeRunner{report: r, name: probe.name})
		resp, requestErr := client.Do(req)
		if requestErr != nil {
			cancel()
			r.Blockers = append(r.Blockers, probe.name+": "+redact(requestErr.Error()))
			return false
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
		resp.Body.Close()
		cancel()
		r.Checks[len(r.Checks)-1].PublicOutput = fmt.Sprintf("HTTP %d; declared body bytes=%d; read body bytes=%d; expected JSON shape=%t; read error=%v",
			resp.StatusCode, resp.ContentLength, len(data), validProbeBody(probe.method, data), readErr)
		if resp.StatusCode != probe.status || readErr != nil || len(data) > 4<<20 || !validProbeBody(probe.method, data) {
			r.Blockers = append(r.Blockers, fmt.Sprintf("%s: HTTP %d; body error: %v", probe.name, resp.StatusCode, readErr))
			return false
		}
		r.Capabilities[probe.name] = true
	}
	return true
}

func validProbeBody(method string, data []byte) bool {
	if method == http.MethodGet {
		var comments []json.RawMessage
		return json.Unmarshal(data, &comments) == nil && comments != nil
	}
	var failure struct {
		Message string
		Errors  []struct{ Field, Code string }
	}
	if json.Unmarshal(data, &failure) != nil {
		return false
	}
	for _, e := range failure.Errors {
		if e.Field == "body" && e.Code == "invalid" {
			return true
		}
	}
	return strings.Contains(failure.Message, "body") &&
		(strings.Contains(failure.Message, "not a string") || strings.Contains(failure.Message, "must be a string") || strings.Contains(failure.Message, "expected a string"))
}
