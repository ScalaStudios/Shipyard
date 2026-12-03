package main

import (
	"errors"
	"os/exec"
	"runtime"
	"slices"
	"testing"
)

func TestRunnerLabels(t *testing.T) {
	osLabel := "os:" + runtime.GOOS

	got := runnerLabels("linux, GPU ,")
	want := []string{"linux", "gpu", osLabel}
	if !slices.Equal(got, want) {
		t.Fatalf("runnerLabels = %v, want %v", got, want)
	}

	got = runnerLabels("linux," + osLabel)
	want = []string{"linux", osLabel}
	if !slices.Equal(got, want) {
		t.Fatalf("runnerLabels deduped = %v, want %v", got, want)
	}
}

func TestStepFailureNamesTheCause(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	run := func(script string) (int, error) {
		err := exec.Command("sh", "-c", script).Run()
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode(), err
		}
		return 0, err
	}
	st := step{Name: "fuzz every target"}
	code, err := run("exit 3")
	if got := stepFailure(st, code, err, nil); got != `step "fuzz every target" exited with code 3` {
		t.Fatalf("exit: %q", got)
	}
	code, err = run("kill -KILL $$")
	if got := stepFailure(st, code, err, nil); got != `step "fuzz every target" was killed by signal killed` {
		t.Fatalf("signal: %q", got)
	}
	if got := stepFailure(step{Uses: "shipyard/checkout@v1"}, 1, errors.New("clone failed for tok-123"), []string{"tok-123"}); got != `step "shipyard/checkout@v1" failed: clone failed for ***` {
		t.Fatalf("masked error: %q", got)
	}
}
