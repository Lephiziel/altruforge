package github

import (
	"context"
	"encoding/json"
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
		{"new unprotected branch", [][]byte{[]byte("HTTP/2 404 Not Found\n\n{}"), []byte(`[]`), []byte(`{"data":{"repository":{"branchProtectionRules":{"nodes":[]}}}}`)}, nil, true},
		{"existing branch is collision", [][]byte{[]byte("HTTP/2 200 OK\n\n{\"object\":{\"sha\":\"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\"}}"), []byte(`[]`), []byte(`{"data":{"repository":{"branchProtectionRules":{"nodes":[]}}}}`)}, nil, false},
		{"main-only detailed ruleset does not cover owner branch", [][]byte{
			[]byte("HTTP/2 404 Not Found\n\n{}"),
			[]byte(`[{"id":7,"target":"branch","enforcement":"active"}]`),
			[]byte(`{"id":7,"target":"branch","enforcement":"active","conditions":{"ref_name":{"include":["refs/heads/main"],"exclude":[]}}}`),
			[]byte(`{"data":{"repository":{"branchProtectionRules":{"nodes":[]}}}}`),
		}, nil, true},
		{"active matching detailed ruleset", [][]byte{
			[]byte("HTTP/2 404 Not Found\n\n{}"),
			[]byte(`[{"id":8,"target":"branch","enforcement":"active"}]`),
			[]byte(`{"id":8,"target":"branch","enforcement":"active","conditions":{"ref_name":{"include":["refs/heads/altruforge/*"],"exclude":[]}}}`),
		}, nil, false},
		{"ruleset character class protection", [][]byte{
			[]byte("HTTP/2 404 Not Found\n\n{}"),
			[]byte(`[{"id":11,"target":"branch","enforcement":"active"}]`),
			[]byte(`{"id":11,"target":"branch","enforcement":"active","conditions":{"ref_name":{"include":["refs/heads/altruforge/[a-z]*"],"exclude":[]}}}`),
		}, nil, false},
		{"all-branch detailed ruleset", [][]byte{
			[]byte("HTTP/2 404 Not Found\n\n{}"),
			[]byte(`[{"id":9,"target":"branch","enforcement":"active"}]`),
			[]byte(`{"id":9,"target":"branch","enforcement":"active","conditions":{"ref_name":{"include":["~ALL"],"exclude":[]}}}`),
		}, nil, false},
		{"active ruleset without detailed conditions is ambiguous", [][]byte{
			[]byte("HTTP/2 404 Not Found\n\n{}"),
			[]byte(`[{"id":12,"target":"branch","enforcement":"active"}]`),
			[]byte(`{"id":12,"target":"branch","enforcement":"active"}`),
		}, nil, false},
		{"classic main-only protection does not cover owner branch", [][]byte{
			[]byte("HTTP/2 404 Not Found\n\n{}"), []byte(`[]`),
			[]byte(`{"data":{"repository":{"branchProtectionRules":{"nodes":[{"pattern":"main"}]}}}}`),
		}, nil, true},
		{"classic character class protection", [][]byte{
			[]byte("HTTP/2 404 Not Found\n\n{}"), []byte(`[]`),
			[]byte(`{"data":{"repository":{"branchProtectionRules":{"nodes":[{"pattern":"altruforge/[a-z]*"}]}}}}`),
		}, nil, false},
		{"classic double-star matches zero intermediate directories", [][]byte{
			[]byte("HTTP/2 404 Not Found\n\n{}"), []byte(`[]`),
			[]byte(`{"data":{"repository":{"branchProtectionRules":{"nodes":[{"pattern":"altruforge/**/run_*"}]}}}}`),
		}, nil, false},
		{"ambiguous ref lookup", [][]byte{[]byte("HTTP/2 403 Forbidden\n\n{}")}, []error{errors.New("denied")}, false},
		{"ruleset detail failure", [][]byte{
			[]byte("HTTP/2 404 Not Found\n\n{}"), []byte(`[{"id":10,"target":"branch","enforcement":"active"}]`),
		}, []error{nil, nil, errors.New("denied")}, false},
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

func TestOwnerBranchProtectionRulesetExclusionUsesPathnameSemantics(t *testing.T) {
	const target = "altruforge/nested/run_00000000-0000-4000-8000-000000000001"
	for _, exclusion := range []string{
		"refs/heads/altruforge/*",
		"refs/heads/altruforge[^a]run_*",
		"refs/heads/altruforge[.-0]run_*",
		"refs/heads/altruforge/**",
		"refs/heads/altruforge**/run_*",
	} {
		t.Run(exclusion, func(t *testing.T) {
			detail, err := json.Marshal(map[string]any{
				"id": 13, "target": "branch", "enforcement": "active",
				"conditions": map[string]any{"ref_name": map[string]any{
					"include": []string{"~ALL"}, "exclude": []string{exclusion},
				}},
			})
			if err != nil {
				t.Fatal(err)
			}
			f := &fakeRunner{results: [][]byte{
				[]byte("HTTP/2 404 Not Found\n\n{}"),
				[]byte(`[{"id":13,"target":"branch","enforcement":"active"}]`),
				detail,
			}}
			available, err := (Client{Runner: f}).OwnerBranchAvailable(context.Background(), "owner/repo", target)
			if available || err == nil {
				t.Fatalf("nested branch was incorrectly excluded from ~ALL: available=%t err=%v", available, err)
			}
		})
	}
}

func TestOwnerBranchProtectionRejectsLongerStarRunsInRulesetExclusions(t *testing.T) {
	tests := []struct {
		name      string
		exclusion string
		target    string
	}{
		{
			name:      "three stars do not exclude top-level run branch",
			exclusion: "refs/heads/altruforge/***/run_*",
			target:    "altruforge/run_00000000-0000-4000-8000-000000000001",
		},
		{
			name:      "four stars do not exclude nested run branch",
			exclusion: "refs/heads/altruforge/****/run_*",
			target:    "altruforge/one/two/run_00000000-0000-4000-8000-000000000001",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			detail, err := json.Marshal(map[string]any{
				"id": 14, "target": "branch", "enforcement": "active",
				"conditions": map[string]any{"ref_name": map[string]any{
					"include": []string{"~ALL"}, "exclude": []string{tt.exclusion},
				}},
			})
			if err != nil {
				t.Fatal(err)
			}
			f := &fakeRunner{results: [][]byte{
				[]byte("HTTP/2 404 Not Found\n\n{}"),
				[]byte(`[{"id":14,"target":"branch","enforcement":"active"}]`),
				detail,
			}}
			available, err := (Client{Runner: f}).OwnerBranchAvailable(context.Background(), "owner/repo", tt.target)
			if available || err == nil {
				t.Fatalf("branch was incorrectly excluded from ~ALL: available=%t err=%v", available, err)
			}
		})
	}
}

func TestGitHubBranchPatternSupportsGitHubCharacterClassesAndRejectsMalformedPatterns(t *testing.T) {
	for _, tc := range []struct {
		pattern string
		ref     string
		matches bool
		wantErr bool
	}{
		{"altruforge/[a-z]*", "altruforge/run_abc", true, false},
		{"altruforge/[!0-9]*", "altruforge/run_abc", true, false},
		{"altruforge/[^0-9]*", "altruforge/run_abc", true, false},
		{"altruforge/[0-9]*", "altruforge/run_abc", false, false},
		{"altruforge[.-0]run_*", "altruforge/run_abc", false, false},
		{"altruforge/*", "altruforge/nested/run_abc", false, false},
		{"altruforge/*", "altruforge/run_abc", true, false},
		{"altruforge/**/run_*", "altruforge/run_abc", true, false},
		{"altruforge/**/run_*", "altruforge/nested/run_abc", true, false},
		{"altruforge/**", "altruforge/nested/run_abc", false, false},
		{"altruforge**/run_*", "altruforge/nested/run_abc", false, false},
		{"features/é*", "features/éclair", true, false},
		{"altruforge/[abc", "altruforge/run_abc", false, true},
	} {
		matched, err := githubBranchPattern(tc.pattern, tc.ref)
		if matched != tc.matches || (err != nil) != tc.wantErr {
			t.Errorf("githubBranchPattern(%q, %q) = %t, %v; want %t error=%t",
				tc.pattern, tc.ref, matched, err, tc.matches, tc.wantErr)
		}
	}
}

func TestOwnerBranchProtectionPaginatesRuleSummaries(t *testing.T) {
	summary := `{"id":1,"target":"tag","enforcement":"active"}`
	page := "[" + strings.TrimSuffix(strings.Repeat(summary+",", 100), ",") + "]"
	f := &fakeRunner{results: [][]byte{
		[]byte("HTTP/2 404 Not Found\n\n{}"),
		[]byte(page),
		[]byte(`[]`),
		[]byte(`{"data":{"repository":{"branchProtectionRules":{"nodes":[]}}}}`),
	}}
	available, err := (Client{Runner: f}).OwnerBranchAvailable(context.Background(), "owner/repo", "altruforge/run_abc")
	if err != nil || !available {
		t.Fatalf("paginated unprotected branch available=%t err=%v", available, err)
	}
	if len(f.calls) != 4 || !strings.Contains(strings.Join(f.calls[2].args, " "), "page=2") {
		t.Fatalf("ruleset summary pagination did not continue: %#v", f.calls)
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
