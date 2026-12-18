package github

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

type apiInputRunner struct {
	args   []string
	input  []byte
	output []byte
	err    error
}

func (r *apiInputRunner) RunInput(_ context.Context, name string, input []byte, args ...string) ([]byte, error) {
	if name != "gh" {
		return nil, errors.New("unexpected binary")
	}
	r.args = append([]string(nil), args...)
	r.input = append([]byte(nil), input...)
	return append([]byte(nil), r.output...), r.err
}

func TestAPITransportDelegatesAuthToGitHubCLI(t *testing.T) {
	runner := &apiInputRunner{output: []byte("HTTP/2.0 200 OK\r\nDate: Mon, 14 Dec 2026 12:00:00 GMT\r\nContent-Type: application/json\r\n\r\n{\"ok\":true}")}
	client := APIClient(runner)
	req, err := http.NewRequest(http.MethodPost, "https://api.github.com/repos/o/r/issues/3/comments?per_page=10", strings.NewReader(`{"body":"publish"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != `{"ok":true}` {
		t.Fatalf("response: status=%d body=%q", resp.StatusCode, body)
	}
	joined := strings.Join(runner.args, "\x00")
	for _, expected := range []string{"api", "--hostname", "github.com", "--include", "--method", "POST", "--input", "-", "/repos/o/r/issues/3/comments?per_page=10"} {
		if !strings.Contains(joined, expected) {
			t.Errorf("gh arguments omit %q: %#v", expected, runner.args)
		}
	}
	if strings.Contains(joined, "Authorization") || strings.Contains(string(runner.input), "token") {
		t.Fatalf("transport exposed credentials in arguments/body: args=%q body=%q", joined, runner.input)
	}
	if string(runner.input) != `{"body":"publish"}` {
		t.Fatalf("request body not passed via stdin: %q", runner.input)
	}
}

func TestAPITransportReturnsGitHubHTTPErrorResponse(t *testing.T) {
	runner := &apiInputRunner{
		output: []byte("HTTP/2.0 404 Not Found\r\nDate: Mon, 14 Dec 2026 12:00:00 GMT\r\nContent-Type: application/json\r\n\r\n{\"message\":\"Not Found\"}"),
		err:    errors.New("redacted gh failure"),
	}
	req, _ := http.NewRequest(http.MethodGet, "https://api.github.com/repos/o/r", nil)
	resp, err := (APITransport{Runner: runner}).RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status=%d; want 404", resp.StatusCode)
	}
}

func TestAPITransportRejectsNonGitHubTargets(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "https://attacker.example/api", nil)
	if _, err := (APITransport{}).RoundTrip(req); err == nil {
		t.Fatal("accepted non-GitHub target")
	}
}

func TestAPITransportLiveReadOnlyAuthentication(t *testing.T) {
	if os.Getenv("ALTRUFORGE_GH_API_INTEGRATION") != "1" {
		t.Skip("set ALTRUFORGE_GH_API_INTEGRATION=1 to verify read-only gh api authentication")
	}
	req, err := http.NewRequest(http.MethodGet, "https://api.github.com/user", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := APIClient(nil).Do(req)
	if err != nil {
		t.Fatalf("read GitHub account through gh api: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GitHub account API status=%d; want 200", resp.StatusCode)
	}
	var user struct {
		ID int64 `json:"id"`
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&user); err != nil || user.ID < 1 {
		t.Fatalf("GitHub account response did not contain a valid user ID: %v", err)
	}
}
