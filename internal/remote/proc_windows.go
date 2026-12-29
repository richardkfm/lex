package remote

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// hidden starts ssh or ssh-keygen without a console window, which Windows
// would open for a console program that Lex, a GUI program, starts.
func hidden() *syscall.SysProcAttr {
	const createNoWindow = 0x08000000
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

// sshPath is the ssh of Windows' OpenSSH client, when it is not on the
// PATH.
func sshPath() string {
	if p, err := exec.LookPath("ssh"); err == nil {
		return p
	}
	p := filepath.Join(os.Getenv("SystemRoot"), "System32", "OpenSSH", "ssh.exe")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return "ssh"
}

// terminate ends a process, which Windows has no way to ask to.
func terminate(p *os.Process) { p.Kill() }
