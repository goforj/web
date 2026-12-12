package echoweb

import (
	"net"
	"net/http"
	"sync"
	"sync/atomic"
)

// drainNewConnections prevents speculative browser connections from holding up
// shutdown for five seconds. Once a handler starts, net/http owns the drain.
func drainNewConnections(server *http.Server) {
	var pending sync.Map
	var draining atomic.Bool
	server.ConnState = func(conn net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			pending.Store(conn, struct{}{})
			// Accept can race with shutdown after the listener closes.
			if draining.Load() {
				pending.Delete(conn)
				_ = conn.Close()
			}
		case http.StateActive, http.StateClosed:
			// Keep-alive requests repeat StateActive. A missing key needs no global lock.
			pending.Delete(conn)
		}
	}
	server.RegisterOnShutdown(func() {
		draining.Store(true)
		pending.Range(func(key, _ any) bool {
			_ = key.(net.Conn).Close()
			return true
		})
	})
}
