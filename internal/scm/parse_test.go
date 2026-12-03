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
