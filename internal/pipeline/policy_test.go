package pipeline

import (
	"strings"
	"testing"
)

func TestEnvironmentDenied(t *testing.T) {
	t.Parallel()
	prod := Protection{Protected: true, AllowedRefs: []string{"main", "release/*", "refs/tags/v*"}}
	open := Protection{}
	manual := RunPolicy{TriggerType: "manual", Event: "manual", GitRef: "refs/heads/main", ProtectedAuthorized: true}
	push := RunPolicy{TriggerType: "webhook", Event: "push", GitRef: "refs/heads/main", ProtectedAuthorized: true}
	with := func(p RunPolicy, f func(*RunPolicy)) RunPolicy { f(&p); return p }
	cases := []struct {
		name   string
		policy RunPolicy
		env    Protection
		denied string
	}{
		{"unprotected manual", manual, open, ""},
		{"protected manual on allowed ref", manual, prod, ""},
		{"protected push on allowed branch", push, prod, ""},
		{"protected push on release glob", with(push, func(p *RunPolicy) { p.GitRef = "refs/heads/release/1.2" }), prod, ""},
		{"protected tag", with(push, func(p *RunPolicy) { p.GitRef = "refs/tags/v1.0.0" }), prod, ""},
		{"protected push on feature branch", with(push, func(p *RunPolicy) { p.GitRef = "refs/heads/feature" }), prod, "allowed refs"},
		{"tag pattern does not match branch", with(push, func(p *RunPolicy) { p.GitRef = "refs/heads/v1" }), prod, "allowed refs"},
		{"branch named like a tag", with(push, func(p *RunPolicy) { p.GitRef = "refs/tags/main" }), prod, "allowed refs"},
		{"empty ref", with(manual, func(p *RunPolicy) { p.GitRef = "" }), prod, "allowed refs"},
		{"unauthorized principal", with(manual, func(p *RunPolicy) { p.ProtectedAuthorized = false }), prod, "protected"},
		{"push without allowed refs", push, Protection{Protected: true}, "lists no allowed refs"},
		{"schedule without allowed refs", with(push, func(p *RunPolicy) { p.TriggerType = "schedule" }), Protection{Protected: true}, "lists no allowed refs"},
		{"manual without allowed refs", manual, Protection{Protected: true}, ""},
		{"deployment without allowed refs", with(manual, func(p *RunPolicy) { p.TriggerType = "deployment"; p.GitRef = "" }), Protection{Protected: true}, ""},
		{"pull request unprotected", with(push, func(p *RunPolicy) { p.Event = "pull_request" }), open, "pull request"},
		{"pull request sync protected", with(push, func(p *RunPolicy) { p.Event = "pull_request_sync" }), prod, "pull request"},
		{"untrusted", with(manual, func(p *RunPolicy) { p.Untrusted = true }), open, "pull request"},
		{"token restricted elsewhere", with(manual, func(p *RunPolicy) { p.EnvironmentIDs = []string{"other"} }), open, "token"},
		{"token restricted here", with(manual, func(p *RunPolicy) { p.EnvironmentIDs = []string{"env"} }), prod, ""},
	}
	for _, c := range cases {
		got := c.policy.EnvironmentDenied("env", "production", c.env)
		if (c.denied == "") != (got == "") || !strings.Contains(got, c.denied) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.denied)
		}
	}
}

func TestTrustCanEditProtected(t *testing.T) {
	t.Parallel()
	if !(Trust{ProtectedAuthority: true}).CanEditProtected() {
		t.Fatal("authorized editor rejected")
	}
	if (Trust{ProtectedAuthority: true, EnvironmentIDs: []string{"x"}}).CanEditProtected() {
		t.Fatal("environment-restricted token must not mark a definition as protected")
	}
	if (Trust{}).CanEditProtected() {
		t.Fatal("unauthorized editor accepted")
	}
}
