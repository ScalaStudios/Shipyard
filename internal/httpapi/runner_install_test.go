package httpapi

import (
	"os/exec"
	"strings"
	"testing"
)

func TestRunnerInstallScriptIsolatesRunners(t *testing.T) {
	script := renderRunnerInstallScript("https://ci.example.test", "tok", "runner-2", "linux", "docker")
	for _, want := range []string{
		`volume="shipyard-runner-${SHIPYARD_RUNNER_NAME}"`,
		`-v "$workdir:$workdir"`,
		`-e SHIPYARD_WORKDIR="$workdir"`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script missing %q", want)
		}
	}
	if strings.Contains(script, "shipyard-runner-data") {
		t.Error("script still uses the shared runner volume")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not installed")
	}
	cmd := exec.Command("bash", "-n")
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("bash -n: %v\n%s", err, out)
	}
}
