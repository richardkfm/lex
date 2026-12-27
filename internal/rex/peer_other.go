//go:build !darwin && !linux

package rex

import (
	"net"
	"os"
)

// peerUID is the user of the program at the other end of conn: this one, as
// on Windows each user has a temporary directory of their own.
func peerUID(*net.UnixConn) (int, error) { return os.Geteuid(), nil }
