package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/version"
)

type heartbeatReply struct {
	ServerVersion string `json:"server_version"`
	Action        string `json:"action"`
}

type updater struct {
	serverURL    string
	token        string
	tokenFile    string
	tokenFromEnv bool
	auto         bool
	retryAt      time.Time
}

func platform() string {
	return runtime.GOOS + "-" + runtime.GOARCH
}

func heartbeat(client *http.Client, serverURL, token string, labels []string) heartbeatReply {
	body, _ := json.Marshal(map[string]any{"labels": labels, "version": version.Version, "platform": platform()})
	req, _ := http.NewRequest(http.MethodPost, serverURL+"/api/v1/runner/heartbeat", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return heartbeatReply{}
	}
	defer resp.Body.Close()
	var reply heartbeatReply
	if resp.StatusCode == http.StatusOK {
		_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&reply)
	}
	return reply
}

func (u *updater) handle(reply heartbeatReply) {
	switch {
	case reply.Action == "restart":
		fmt.Println("restart requested")
		u.fail(u.restart())
	case reply.Action == "update" && !u.auto:
		fmt.Println("update requested, but SHIPYARD_RUNNER_AUTO_UPDATE=false: ignoring")
	case reply.Action == "update":
		fmt.Println("update requested")
		u.fail(u.update())
	case u.auto && reply.ServerVersion != "" && reply.ServerVersion != "dev" && reply.ServerVersion != version.Version:
		if u.retryAt.IsZero() {
			u.retryAt = time.Now().Add(jitter(time.Minute))
		}
		if time.Now().Before(u.retryAt) {
			return
		}
		fmt.Printf("server is %s, runner is %s: updating\n", reply.ServerVersion, version.Version)
		u.fail(u.update())
	}
}

func jitter(max time.Duration) time.Duration {
	return time.Duration(rand.Int64N(int64(max)))
}

func (u *updater) fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "runner update failed:", err)
		u.retryAt = time.Now().Add(10*time.Minute + jitter(5*time.Minute))
	}
}

func secureServer(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if parsed.Scheme == "https" {
		return nil
	}
	if ip := net.ParseIP(parsed.Hostname()); parsed.Hostname() == "localhost" || ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("refusing to download a runner over %s; set SHIPYARD_URL to https", parsed.Scheme)
}

func (u *updater) update() error {
	exe, err := executable()
	if err != nil {
		return err
	}
	installed, err := u.install(exe)
	if err != nil {
		return err
	}
	fmt.Printf("updated runner %s -> %s\n", version.Version, installed)
	return u.restart()
}

func executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

func (u *updater) install(exe string) (string, error) {
	if err := secureServer(u.serverURL); err != nil {
		return "", err
	}
	req, _ := http.NewRequest(http.MethodGet, u.serverURL+"/api/v1/runner/binary?platform="+platform(), nil)
	req.Header.Set("Authorization", "Bearer "+u.token)
	resp, err := (&http.Client{Timeout: 10 * time.Minute}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("server returned %s", resp.Status)
	}
	want, wantVersion := resp.Header.Get("X-Checksum-Sha256"), resp.Header.Get("X-Shipyard-Version")
	if want == "" || wantVersion == "" {
		return "", errors.New("server sent no checksum or version")
	}
	tmp, err := os.CreateTemp(filepath.Dir(exe), ".shipyard-runner-update-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	sum := sha256.New()
	_, err = io.Copy(io.MultiWriter(tmp, sum), resp.Body)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	if got := hex.EncodeToString(sum.Sum(nil)); got != want {
		return "", fmt.Errorf("checksum mismatch: got %s, want %s", got, want)
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return "", err
	}
	out, err := exec.Command(tmp.Name(), "-version").Output()
	if err != nil {
		return "", fmt.Errorf("new runner does not start: %w", err)
	}
	if got := strings.TrimSpace(string(out)); got != wantVersion {
		return "", fmt.Errorf("new runner reports %q, want %q", got, wantVersion)
	}
	return wantVersion, replaceExecutable(tmp.Name(), exe)
}

func (u *updater) restart() error {
	exe, err := executable()
	if err != nil {
		return err
	}
	env := os.Environ()
	if b, err := os.ReadFile(u.tokenFile); u.tokenFile != "" && err == nil && strings.TrimSpace(string(b)) == u.token {
		env = append(env, "SHIPYARD_RUNNER_TOKEN_FILE="+u.tokenFile)
	} else if u.tokenFromEnv {
		env = append(env, "SHIPYARD_RUNNER_TOKEN="+u.token)
	} else {
		return errors.New("the runner token is not in a token file or SHIPYARD_RUNNER_TOKEN, so a restarted runner could not authenticate; set SHIPYARD_RUNNER_TOKEN_FILE")
	}
	return restartProcess(exe, env)
}
