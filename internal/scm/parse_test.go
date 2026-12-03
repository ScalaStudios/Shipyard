package scm

import (
	"net/http"
	"testing"
)

func TestParseGitHubPush(t *testing.T) {
	t.Parallel()
	body := []byte(`{"ref":"refs/heads/main","after":"abcdef0123456789abcdef0123456789abcdef01","repository":{"name":"shipyard","owner":{"login":"Shipyard"}}}`)
	ev := ParseEvent("github", "push", body)
	if !ev.ShouldBuild || ev.GitRef != "refs/heads/main" || ev.RepoOwner != "Shipyard" {
		t.Fatalf("unexpected event: %+v", ev)
	}
}

func TestParseGitLabMR(t *testing.T) {
	t.Parallel()
	body := []byte(`{"object_kind":"merge_request","project":{"path_with_namespace":"org/repo","name":"repo"},"object_attributes":{"iid":12,"action":"open","source_branch":"feat","title":"hi","last_commit":{"id":"deadbeef"}}}`)
	ev := ParseEvent("gitlab", "Merge Request Hook", body)
	if !ev.ShouldBuild || ev.PRNumber != 12 || ev.RepoOwner != "org" {
		t.Fatalf("unexpected event: %+v", ev)
	}
}

func TestParseGiteaPullRequestSynchronized(t *testing.T) {
	t.Parallel()
	body := []byte(`{"action":"synchronized","number":7,"pull_request":{"number":7,"title":"feat","head":{"ref":"feat","sha":"abc123"}},"repository":{"name":"repo","owner":{"username":"org"}}}`)
	ev := ParseEvent("gitea", "pull_request", body)
	if !ev.ShouldBuild || ev.PRNumber != 7 || ev.GitSHA != "abc123" {
		t.Fatalf("unexpected event: %+v", ev)
	}
}

func TestParseGitLabPushDeleteBranch(t *testing.T) {
	t.Parallel()
	body := []byte(`{"object_kind":"push","ref":"refs/heads/gone","checkout_sha":null,"after":"0000000000000000000000000000000000000000","project":{"path_with_namespace":"org/repo","name":"repo"}}`)
	ev := ParseEvent("gitlab", "Push Hook", body)
	if ev.ShouldBuild {
		t.Fatalf("expected no build for branch delete: %+v", ev)
	}
}

func TestVerifyGitLabToken(t *testing.T) {
	t.Parallel()
	h := http.Header{}
	h.Set("X-Gitlab-Token", "s3cret")
	if !VerifyRequest("gitlab", "s3cret", h, nil) {
		t.Fatal("expected gitlab token ok")
	}
	h.Set("X-Gitlab-Token", "nope")
	if VerifyRequest("gitlab", "s3cret", h, nil) {
		t.Fatal("expected gitlab token fail")
	}
}

func TestParseGitHubPullRequestContext(t *testing.T) {
	pr := `"pull_request":{"number":7,"title":"ci: port to shipyard","head":{"ref":"ci/shipyard","sha":"abc"},"base":{"sha":"base123"}}`
	edited := ParseEvent("github", "pull_request", []byte(`{"action":"edited","changes":{"title":{"from":"wip"}},`+pr+`}`))
	if !edited.ShouldBuild || edited.PRBaseSHA != "base123" || edited.Title != "ci: port to shipyard" || edited.PRNumber != 7 {
		t.Fatalf("title edit: %+v", edited)
	}
	bodyEdit := ParseEvent("github", "pull_request", []byte(`{"action":"edited","changes":{"body":{"from":""}},`+pr+`}`))
	if bodyEdit.ShouldBuild {
		t.Fatal("body-only edit should not build")
	}
}

func TestParsePullRequestFork(t *testing.T) {
	cases := map[string]struct {
		provider, event, body string
		fork                  bool
	}{
		"same repo":      {"gitea", "pull_request", `{"action":"opened","pull_request":{"number":1,"head":{"ref":"x","sha":"a","repo":{"id":5,"full_name":"o/r"}},"base":{"repo":{"id":5,"full_name":"o/r"}}}}`, false},
		"fork":           {"github", "pull_request", `{"action":"opened","pull_request":{"number":1,"head":{"ref":"main","sha":"a","repo":{"id":9,"full_name":"m/r"}},"base":{"repo":{"id":5,"full_name":"o/r"}}}}`, true},
		"by name":        {"gitea", "pull_request", `{"action":"opened","pull_request":{"number":1,"head":{"ref":"x","sha":"a","repo":{"full_name":"O/R"}},"base":{"repo":{"full_name":"o/r"}}}}`, false},
		"deleted fork":   {"github", "pull_request", `{"action":"opened","pull_request":{"number":1,"head":{"ref":"x","sha":"a","repo":null},"base":{"repo":{"id":5}}}}`, true},
		"gitlab same":    {"gitlab", "Merge Request Hook", `{"object_kind":"merge_request","object_attributes":{"iid":1,"action":"open","source_project_id":3,"target_project_id":3}}`, false},
		"gitlab fork":    {"gitlab", "Merge Request Hook", `{"object_kind":"merge_request","object_attributes":{"iid":1,"action":"open","source_project_id":4,"target_project_id":3}}`, true},
		"gitlab unknown": {"gitlab", "Merge Request Hook", `{"object_kind":"merge_request","object_attributes":{"iid":1,"action":"open"}}`, true},
	}
	for name, c := range cases {
		if got := ParseEvent(c.provider, c.event, []byte(c.body)).Fork; got != c.fork {
			t.Errorf("%s: fork = %v, want %v", name, got, c.fork)
		}
	}
}
