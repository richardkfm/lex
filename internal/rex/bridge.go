package rex

import (
	"errors"
	"io"
	"net"
	"time"

	"lex/internal/mux"
)

// BridgeTarget is what the app names the streams it opens to a bridge:
// connections to the session server.
const BridgeTarget = "rex"

// The bridge pings the app, and ends once the app was silent for
// bridgeTimeout: an app that pings every few seconds is gone, as a laptop
// that went to sleep, and the next connection starts another bridge. The
// sessions go on.
const (
	bridgeInterval = 15 * time.Second
	bridgeTimeout  = time.Minute
)

// Bridge serves the streams of a mux session on rw: the standard input and
// output that ssh gives `lex-server bridge` on another machine. Each stream
// is a connection to the session server, which the bridge starts when none
// runs. It returns when the session ends: rw closed, or the app silent.
func Bridge(rw io.ReadWriteCloser) error {
	s := mux.New(rw, false, func(st *mux.Stream) {
		if st.Target() != BridgeTarget {
			st.CloseWithError("rex: the bridge serves no " + st.Target())
			return
		}
		conn, err := dialServer()
		if err != nil {
			st.CloseWithError(err.Error())
			return
		}
		splice(st, conn)
	})
	go s.KeepAlive(bridgeInterval, bridgeTimeout)
	<-s.Done()
	if err := s.Err(); !errors.Is(err, io.EOF) && !errors.Is(err, mux.ErrClosed) {
		return err
	}
	return nil
}

// splice copies a to b and b to a until either ends, then closes both.
func splice(a, b net.Conn) {
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		io.Copy(dst, src)
		done <- struct{}{}
	}
	go cp(a, b)
	go cp(b, a)
	<-done
	a.Close()
	b.Close()
	<-done
}
