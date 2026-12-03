package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestStepEnvCarriesNoRunnerCredentials(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses bash")
	}
	file := filepath.Join(t.TempDir(), "runner.token")
	if err := os.WriteFile(file, []byte("sy_runner_from_file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHIPYARD_RUNNER_TOKEN", "sy_runner_from_env")
	t.Setenv("SHIPYARD_REGISTRATION_TOKEN", "sy_registration_from_env")
	t.Setenv("SHIPYARD_RUNNER_TOKEN_FILE", file)
	t.Setenv("HOST_ONLY_SECRET", "host-only-value")
	t.Setenv("SHIPYARD_STEP_ENV", "PASSED_TO_STEPS")
	t.Setenv("PASSED_TO_STEPS", "visible")
	if token, _, _ := runnerCredentials(); token != "sy_runner_from_env" {
		t.Fatalf("runner token = %q", token)
	}
	cmd := exec.Command("bash", "-lc", "env")
	cmd.Env = stepEnv(leaseJobResp{ID: "job", RunID: "run", Name: "fork-pr"}, t.TempDir())
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	credentials := []string{"sy_runner_from_env", "sy_registration_from_env", file}
	for _, c := range []struct {
		name, env string
		leaked    []string
	}{
		{"step", string(out), append(credentials, "host-only-value")},
		{"checkout", strings.Join(hostEnv(), "\n"), append(credentials, "host-only-value")},
		{"runner process", strings.Join(os.Environ(), "\n"), credentials},
	} {
		for _, leaked := range c.leaked {
			if strings.Contains(c.env, leaked) {
				t.Errorf("%s environment exposes %q", c.name, leaked)
			}
		}
	}
	if !slices.Contains(strings.Split(string(out), "\n"), "PASSED_TO_STEPS=visible") {
		t.Errorf("step environment lost the allowed variable:\n%s", out)
	}
}
