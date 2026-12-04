//go:build !windows

package main

import (
	"os"
	"syscall"
)

func replaceExecutable(src, dst string) error {
	return os.Rename(src, dst)
}

func restartProcess(exe string, env []string) error {
	return syscall.Exec(exe, os.Args, env)
}
