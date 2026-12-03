package main

import (
	"os/exec"
	"syscall"
)

func init() {
	hardenProcess = func() error {
		if _, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, syscall.PR_SET_DUMPABLE, 0, 0); errno != 0 {
			return errno
		}
		return nil
	}
	setStepCredential = runAsUser
}

func runAsUser(cmd *exec.Cmd, uid, gid uint32) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: gid}}
	return nil
}
