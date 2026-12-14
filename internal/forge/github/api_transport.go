package github

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

type InputRunner interface {
	RunInput(context.Context, string, []byte, ...string) ([]byte, error)
}

// APITransport delegates authenticated API calls to GitHub CLI. It never
// reads or exports gh's credential; gh owns authentication and token handling.
type APITransport struct {
	Runner InputRunner
}

func (t APITransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req == nil || req.URL == nil || req.URL.Scheme != "https" || !strings.EqualFold(req.URL.Host, "api.github.com") {
		return nil, errors.New("GitHub CLI API transport only supports https://api.github.com")
	}
	runner := t.Runner
	if runner == nil {
		runner = ExecRunner{}
	}
	var body []byte
	var err error
	if req.Body != nil {
		body, err = io.ReadAll(io.LimitReader(req.Body, 4<<20+1))
		if err != nil {
			return nil, errors.New("cannot read bounded GitHub API request body")
		}
		if len(body) > 4<<20 {
			return nil, errors.New("GitHub API request body exceeds 4 MiB")
		}
	}
	endpoint := req.URL.EscapedPath()
	if req.URL.RawQuery != "" {
		endpoint += "?" + req.URL.RawQuery
	}
	if endpoint == "" || strings.HasPrefix(endpoint, "//") || strings.ContainsAny(endpoint, "\r\n") {
		return nil, errors.New("invalid GitHub API endpoint")
	}
	args := []string{"api", "--hostname", "github.com", "--include", "--method", req.Method}
	for _, name := range []string{"Accept", "X-GitHub-Api-Version", "Content-Type"} {
		if value := req.Header.Get(name); value != "" {
			args = append(args, "--header", name+": "+value)
		}
	}
	if req.Body != nil {
		args = append(args, "--input", "-")
	}
	args = append(args, endpoint)
	raw, runErr := runner.RunInput(req.Context(), "gh", body, args...)
	reader := bufio.NewReader(bytes.NewReader(raw))
	resp, parseErr := http.ReadResponse(reader, req)
	if parseErr != nil {
		if runErr != nil {
			return nil, errors.New("GitHub CLI API request failed")
		}
		return nil, fmt.Errorf("parse GitHub CLI API response: %w", parseErr)
	}
	if runErr != nil && (resp.StatusCode < 400 || resp.StatusCode > 599) {
		resp.Body.Close()
		return nil, errors.New("GitHub CLI API request failed")
	}
	resp.Request = req
	return resp, nil
}

func APIClient(runner InputRunner) *http.Client {
	return &http.Client{Transport: APITransport{Runner: runner}}
}

func APIEndpoint(target string) (string, error) {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "api.github.com") {
		return "", errors.New("unsupported GitHub API URL")
	}
	return u.EscapedPath(), nil
}
