package rex

import (
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

const defaultShell = "/bin/sh"

func openMaster() (*os.File, string, error) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, "", fmt.Errorf("pty: %w", err)
	}
	// Through SyscallConn, not Fd, which would make the file blocking: a
	// Close could then not end a Read or a Write that waits.
	n := 0
	rc, err := master.SyscallConn()
	if err == nil {
		var ioErr error
		err = rc.Control(func(fd uintptr) {
			if ioErr = unix.IoctlSetPointerInt(int(fd), unix.TIOCSPTLCK, 0); ioErr == nil {
				n, ioErr = unix.IoctlGetInt(int(fd), unix.TIOCGPTN)
			}
		})
		if err == nil {
			err = ioErr
		}
	}
	if err != nil {
		master.Close()
		return nil, "", fmt.Errorf("pty: %w", err)
	}
	return master, fmt.Sprintf("/dev/pts/%d", n), nil
}

// awaitEnd returns once the process ended, and leaves it for wait to ask
// how.
func (p *pty) awaitEnd() {
	for unix.Waitid(unix.P_PID, p.pid(), nil, unix.WEXITED|unix.WNOWAIT, nil) == unix.EINTR {
	}
}
