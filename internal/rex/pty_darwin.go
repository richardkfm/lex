package rex

import (
	"bytes"
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

const defaultShell = "/bin/zsh"

// The ioctls of grantpt, unlockpt and ptsname on macOS (sys/ttycom.h).
const (
	tiocptygrant = 0x20007454
	tiocptyunlk  = 0x20007452
	tiocptygname = 0x40807453
)

func openMaster() (*os.File, string, error) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, "", fmt.Errorf("pty: %w", err)
	}
	// Through SyscallConn, not Fd, which would make the file blocking: a
	// Close could then not end a Read or a Write that waits.
	rc, err := master.SyscallConn()
	if err != nil {
		master.Close()
		return nil, "", fmt.Errorf("pty: %w", err)
	}
	var name [128]byte
	for _, step := range []struct {
		req uintptr
		arg unsafe.Pointer
	}{{tiocptygrant, nil}, {tiocptyunlk, nil}, {tiocptygname, unsafe.Pointer(&name[0])}} {
		var e syscall.Errno
		err := rc.Control(func(fd uintptr) {
			_, _, e = syscall.Syscall(syscall.SYS_IOCTL, fd, step.req, uintptr(step.arg))
		})
		if err == nil && e != 0 {
			err = e
		}
		if err != nil {
			master.Close()
			return nil, "", fmt.Errorf("pty: %w", err)
		}
	}
	n := bytes.IndexByte(name[:], 0)
	if n < 0 {
		n = len(name)
	}
	return master, string(name[:n]), nil
}

// awaitEnd would return once the process ended, for an upgrade, which only
// Linux has.
func (p *pty) awaitEnd() {}
