package echoweb

import (
	"net"
	"net/http"
	"sync"
)

// drainNewConnections prevents speculative browser connections from holding up
// shutdown for five seconds. Once a handler starts, net/http owns the drain.
func drainNewConnections(server *http.Server) {
	var mu sync.Mutex
	pending := make(map[net.Conn]struct{})
	server.ConnState = func(conn net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			mu.Lock()
			if pending == nil {
				mu.Unlock()
				// Accept can race with shutdown after the listener closes.
				_ = conn.Close()
				return
			}
			pending[conn] = struct{}{}
			mu.Unlock()
		case http.StateActive, http.StateClosed:
			mu.Lock()
			delete(pending, conn)
			mu.Unlock()
		}
	}
	server.RegisterOnShutdown(func() {
		mu.Lock()
		conns := pending
		pending = nil
		mu.Unlock()
		for conn := range conns {
			_ = conn.Close()
		}
	})
}
