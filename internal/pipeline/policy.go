package pipeline

import (
	"fmt"
	"slices"
	"strings"
)

type Trust struct {
	ProtectedAuthority bool
	EnvironmentIDs     []string
	Untrusted          bool
}

func (t Trust) CanEditProtected() bool {
	return t.ProtectedAuthority && len(t.EnvironmentIDs) == 0
}

type Protection struct {
	Protected   bool
	AllowedRefs []string
}

type RunPolicy struct {
	TriggerType         string
	Event               string
	GitRef              string
	Untrusted           bool
	ProtectedAuthorized bool
	EnvironmentIDs      []string
}

func (p RunPolicy) EnvironmentDenied(envID, slug string, env Protection) string {
	switch {
	case p.Untrusted || NormalizeEvent(p.Event) == "pull_request":
		return fmt.Sprintf("environment %q: pull request runs never receive environment secrets", slug)
	case len(p.EnvironmentIDs) > 0 && !slices.Contains(p.EnvironmentIDs, envID):
		return fmt.Sprintf("environment %q: the token that started this run is not allowed to use it", slug)
	case !env.Protected:
		return ""
	case !p.ProtectedAuthorized:
		return fmt.Sprintf("environment %q is protected: the run was not started by someone allowed to deploy to it, or the pipeline was last saved by someone who is not", slug)
	case len(env.AllowedRefs) == 0 && p.TriggerType != "manual" && p.TriggerType != "deployment":
		return fmt.Sprintf("environment %q is protected and lists no allowed refs: only manual runs and deployments can use it", slug)
	case len(env.AllowedRefs) > 0 && !RefAllowed(env.AllowedRefs, p.GitRef):
		return fmt.Sprintf("environment %q is protected: ref %q is not one of its allowed refs", slug, p.GitRef)
	}
	return ""
}

func RefAllowed(patterns []string, ref string) bool {
	if ref == "" {
		return false
	}
	full := fullRef(ref)
	return slices.ContainsFunc(patterns, func(p string) bool { return matchBranch(fullRef(p), full) })
}

func fullRef(ref string) string {
	if strings.HasPrefix(ref, "refs/") {
		return ref
	}
	return "refs/heads/" + ref
}
