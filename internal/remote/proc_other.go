//go:build !windows

package remote

import "syscall"

func hidden() *syscall.SysProcAttr { return nil }

func sshPath() string { return "ssh" }
