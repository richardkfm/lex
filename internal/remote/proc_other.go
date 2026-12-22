//go:build !windows

package remote

import (
	"os"
	"syscall"
)

func hidden() *syscall.SysProcAttr { return nil }

func sshPath() string { return "ssh" }

// terminate asks a process to end.
func terminate(p *os.Process) { p.Signal(syscall.SIGTERM) }
