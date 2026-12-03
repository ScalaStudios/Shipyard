package main

import (
	"os/exec"
	"syscall"
)

func init() {
	setStepCredential = runAsUser
}

func runAsUser(cmd *exec.Cmd, uid, gid uint32) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: gid}}
	return nil
}
