//go:build darwin || windows

package rex

import (
	"errors"
	"io"
)

type handover struct{}

func takeHandover() *handover    { return nil }
func (h *handover) serve() error { return nil }

func (s *Server) upgrade(string, *lineConn, int64) error { return errNoUpgrade }

var errNoUpgrade = errors.New("this session server cannot be replaced while it runs")

// TryHandover is for Linux.
func TryHandover(io.Reader) error { return errNoUpgrade }
