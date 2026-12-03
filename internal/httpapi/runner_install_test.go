package httpapi

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

func TestRunnerInstallScriptMountsDockerSocketOnlyOnOptIn(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil || runtime.GOOS == "windows" {
		t.Skip("needs bash and unix sockets")
	}
	dir := t.TempDir()
	sockDir, err := os.MkdirTemp("", "sock")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(sockDir)
	socket := filepath.Join(sockDir, "docker.sock")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	bin := filepath.Join(dir, "bin")
	for name, body := range map[string]string{
		"docker": "#!/bin/sh\necho \"$@\" >> \"$DOCKER_LOG\"\n",
		"git":    "#!/bin/sh\nfor last; do :; done\nmkdir -p \"$last\"\n",
	} {
		if err := os.MkdirAll(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	script := renderRunnerInstallScript("https://ci.example.test", "tok", "runner-2", "linux", "docker")
	install := func(optIn string) string {
		t.Helper()
		log := filepath.Join(dir, "docker-"+optIn+".log")
		cmd := exec.Command("bash", "-s")
		cmd.Stdin = strings.NewReader(script)
		cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + dir, "TMPDIR=" + dir, "DOCKER_SOCKET=" + socket, "DOCKER_LOG=" + log, "SHIPYARD_MOUNT_DOCKER_SOCKET=" + optIn}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("install: %v\n%s", err, out)
		}
		calls, _ := os.ReadFile(log)
		return string(calls)
	}
	if calls := install(""); strings.Contains(calls, socket) {
		t.Errorf("installer mounted the Docker socket without opt-in:\n%s", calls)
	}
	if calls := install("true"); !strings.Contains(calls, socket+":/var/run/docker.sock") {
		t.Errorf("installer ignored the opt-in:\n%s", calls)
	}
}
