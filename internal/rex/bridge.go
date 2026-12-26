package rex

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"time"

	"lex/internal/mux"
)

// BridgeTarget is what the app names the streams it opens to a bridge:
// connections to the session server.
const BridgeTarget = "rex"

// UpgradeTarget is the stream that has the session server replaced by the
// bridge's build: it carries the answer, an UpgradeAnswer.
const UpgradeTarget = "upgrade"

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
		if t := st.Target(); t != BridgeTarget && t != UpgradeTarget {
			st.CloseWithError("rex: the bridge serves no " + st.Target())
			return
		}
		conn, err := dialServer()
		if err != nil {
			st.CloseWithError(err.Error())
			return
		}
		if st.Target() == UpgradeTarget {
			defer st.Close()
			defer conn.Close()
			exe, _ := Executable()
			var a UpgradeAnswer
			if err := requestUpgrade(conn, exe); err != nil {
				a.Error = err.Error()
			}
			b, _ := json.Marshal(a)
			st.Write(append(b, '\n'))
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

// UpgradeAnswer tells how an upgrade went: well, without an Error.
type UpgradeAnswer struct {
	Error string `json:"error,omitempty"`
}

// requestUpgrade has the server on conn replaced by the one at exe. The
// connection outlives that, and the new server answers.
func requestUpgrade(conn net.Conn, exe string) error {
	b, _ := json.Marshal(Request{ID: 1, Op: "upgrade", Exe: exe})
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return err
	}
	var res Response
	if err := json.NewDecoder(conn).Decode(&res); err != nil {
		return fmt.Errorf("the session server ended: %w", err)
	}
	if res.Error != "" {
		return errors.New(res.Error)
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
