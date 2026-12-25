package github

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type call struct {
	name string
	args []string
}
type fakeRunner struct {
	calls   []call
	results [][]byte
	errs    []error
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, call{name, append([]string(nil), args...)})
	i := len(f.calls) - 1
	if i < len(f.errs) && f.errs[i] != nil {
		return nil, f.errs[i]
	}
	if i < len(f.results) {
		return f.results[i], nil
	}
	return nil, nil
}

func TestAccountUsesSupportedGHAuthWithoutPrintingCredential(t *testing.T) {
	f := &fakeRunner{results: [][]byte{[]byte("authenticated\n"), []byte("contributor\n")}}
	got, err := (Client{Runner: f}).Account(context.Background())
	if err != nil || got != "contributor" {
		t.Fatalf("Account() = %q, %v", got, err)
	}
	want := []call{{"gh", []string{"auth", "status", "--hostname", "github.com"}}, {"gh", []string{"api", "user", "--jq", ".login"}}}
	if !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("calls = %#v", f.calls)
	}
}

func TestAccountRedactsFailureOutput(t *testing.T) {
	f := &fakeRunner{errs: []error{errors.New("token=secret")}}
	_, err := (Client{Runner: f}).Account(context.Background())
	if err == nil || err.Error() != string(AuthenticationRevoked) {
		t.Fatalf("error = %v", err)
	}
}

func TestAuthenticatedUserReturnsOnlyPublicIdentity(t *testing.T) {
	f := &fakeRunner{results: [][]byte{[]byte("authenticated\n"), []byte(`{"login":"contributor","id":123}`)}}
	login, id, err := (Client{Runner: f}).AuthenticatedUser(context.Background())
	if err != nil || login != "contributor" || id != 123 {
		t.Fatalf("AuthenticatedUser() = %q, %d, %v", login, id, err)
	}
	if strings.Contains(strings.Join(f.calls[1].args, " "), "token") {
		t.Fatalf("identity query attempted credential access: %#v", f.calls)
	}
}

func TestOwnerTargetRequiresNumericOwnerAndPushPermission(t *testing.T) {
	tests := []struct {
		name string
		repo string
		want bool
	}{
		{"owner with push", `{"full_name":"owner/repo","clone_url":"https://github.com/owner/repo.git","default_branch":"main","visibility":"public","owner":{"login":"owner","id":123},"permissions":{"push":true}}`, true},
		{"wrong numeric owner", `{"full_name":"owner/repo","clone_url":"https://github.com/owner/repo.git","default_branch":"main","visibility":"public","owner":{"login":"owner","id":456},"permissions":{"push":true}}`, false},
		{"no push access", `{"full_name":"owner/repo","clone_url":"https://github.com/owner/repo.git","default_branch":"main","visibility":"public","owner":{"login":"owner","id":123},"permissions":{"push":false}}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeRunner{results: [][]byte{[]byte("ok"), []byte(`{"login":"owner","id":123}`), []byte(tt.repo)}}
			_, _, _, err := (Client{Runner: f}).OwnerTarget(context.Background(), "owner/repo", "altruforge/")
			if (err == nil) != tt.want {
				t.Fatalf("OwnerTarget error = %v, want success %t", err, tt.want)
			}
			if len(f.calls) != 3 {
				t.Fatalf("authorization did not resolve user, repository and permission: %#v", f.calls)
			}
		})
	}
}

func TestOwnerBranchAvailabilityFailsClosedForAmbiguousAndProtectedTargets(t *testing.T) {
	tests := []struct {
		name    string
		results [][]byte
		errs    []error
		want    bool
	}{
		{"new unprotected branch", [][]byte{[]byte("HTTP/2 404 Not Found\n\n"), []byte(`[]`), []byte(`{"data":{"repository":{"branchProtectionRules":{"nodes":[]}}}}`)}, nil, true},
		{"existing branch", [][]byte{[]byte("HTTP/2 200 OK\n\n"), []byte(`[]`)}, nil, false},
		{"active matching ruleset", [][]byte{[]byte("HTTP/2 404 Not Found\n\n"), []byte(`[{"enforcement":"active","target":"branch","conditions":{"ref_name":{"include":["refs/heads/altruforge/*"],"exclude":[]}}}]`)}, nil, false},
		{"all-branch ruleset", [][]byte{[]byte("HTTP/2 404 Not Found\n\n"), []byte(`[{"enforcement":"active","target":"branch","conditions":{"ref_name":{"include":["~ALL"],"exclude":[]}}}]`)}, nil, false},
		{"classic branch protection", [][]byte{[]byte("HTTP/2 404 Not Found\n\n"), []byte(`[]`), []byte(`{"data":{"repository":{"branchProtectionRules":{"nodes":[{"pattern":"altruforge/*"}]}}}}`)}, nil, false},
		{"ambiguous ref lookup", [][]byte{[]byte("HTTP/2 403 Forbidden\n\n")}, []error{errors.New("denied")}, false},
		{"ruleset lookup failure", [][]byte{[]byte("HTTP/2 404 Not Found\n\n")}, []error{nil, errors.New("denied")}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeRunner{results: tt.results, errs: tt.errs}
			available, err := (Client{Runner: f}).OwnerBranchAvailable(context.Background(), "owner/repo", "altruforge/run_abc")
			if (err == nil && available) != tt.want || (err != nil && tt.want) {
				t.Fatalf("available=%t err=%v, want available=%t", available, err, tt.want)
			}
		})
	}
}

func TestPublicRepositoryRejectsPrivateTarget(t *testing.T) {
	f := &fakeRunner{results: [][]byte{[]byte(`{"full_name":"team/private","visibility":"private","clone_url":"https://github.com/team/private.git","default_branch":"main"}`)}}
	_, err := (Client{Runner: f}).PublicRepository(context.Background(), "team/private")
	if err == nil {
		t.Fatal("private repository was accepted")
	}
}

func TestSlugRejectsArguments(t *testing.T) {
	for _, slug := range []string{"owner/repo --help", "owner/../repo", "owner", "owner/repo\n"} {
		if validSlug(slug) {
			t.Errorf("accepted %q", slug)
		}
	}
}

func TestForkReusesExistingForkWithoutCreateRetry(t *testing.T) {
	listed := []byte(`{"full_name":"user/renamed","fork":true,"owner":{"login":"user"}}`)
	detail := []byte(`{"full_name":"user/renamed","fork":true,"owner":{"login":"user"},"parent":{"full_name":"upstream/repo"}}`)
	f := &fakeRunner{results: [][]byte{listed, detail}}
	_, err := (Client{Runner: f}).Fork(context.Background(), Repository{FullName: "upstream/repo"}, "user")
	var classified *Error
	if !errors.As(err, &classified) || classified.Class != ExistingFork {
		t.Fatalf("error = %v", err)
	}
	if len(f.calls) != 2 || !reflect.DeepEqual(f.calls[1].args, []string{"api", "repos/user/renamed"}) {
		t.Fatalf("unexpected calls after existing fork: %#v", f.calls)
	}
}

func TestFailuresAreClassifiedAndRedacted(t *testing.T) {
	for _, tc := range []struct {
		text string
		want Failure
	}{{"HTTP 403 permission denied token=secret", MissingAccess}, {"connection timed out", NetworkFailure}, {"HTTP 401 bad credentials", AuthenticationRevoked}} {
		err := classify(errors.New(tc.text), false)
		if err.Error() != string(tc.want) || strings.Contains(err.Error(), "secret") {
			t.Errorf("classify(%q) = %v", tc.text, err)
		}
	}
}
