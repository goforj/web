package echoweb

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

// TestShutdownDrainsOnlyUnusedConnections covers a browser preconnect alongside a running handler.
func TestShutdownDrainsOnlyUnusedConnections(t *testing.T) {
	s, err := NewServer(ServerConfig{})
	if err != nil {
		t.Fatal(err)
	}
	server := s.httpServer
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan struct{}, 2)
	track := server.ConnState
	server.ConnState = func(c net.Conn, state http.ConnState) {
		track(c, state)
		if state == http.StateNew {
			accepted <- struct{}{}
		}
	}
	started := make(chan struct{})
	release := make(chan struct{})
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-release:
			_, _ = io.WriteString(w, "complete")
		case <-r.Context().Done():
		}
	})
	go server.Serve(listener)
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	dial := func() net.Conn {
		t.Helper()
		c, err := net.DialTimeout("tcp", listener.Addr().String(), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		deadline, _ := ctx.Deadline()
		if err := c.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
		select {
		case <-accepted:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		return c
	}
	unused, active := dial(), dial()
	if _, err := io.WriteString(active, "GET / HTTP/1.1\r\nHost: localhost\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	done := make(chan error, 1)
	go func() { done <- server.Shutdown(ctx) }()
	if _, err := unused.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("unused socket was not closed: %v", err)
	}
	close(release)
	response, err := http.ReadResponse(bufio.NewReader(active), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if body, err := io.ReadAll(response.Body); err != nil || string(body) != "complete" {
		t.Fatalf("active response = %q, %v", body, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// TestShutdownRejectsLatePreconnect covers a connection accepted while the listener is closing.
func TestShutdownRejectsLatePreconnect(t *testing.T) {
	server := &http.Server{}
	drainNewConnections(server)
	conn, peer := net.Pipe()
	defer peer.Close()
	defer conn.Close()
	server.ConnState(conn, http.StateNew)
	if err := server.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := peer.SetReadDeadline(time.Now().Add(time.Second)); err != nil && !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
	if _, err := peer.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("preconnect survived shutdown: %v", err)
	}
	late, other := net.Pipe()
	defer late.Close()
	defer other.Close()
	server.ConnState(late, http.StateNew)
	if err := other.SetReadDeadline(time.Now().Add(time.Second)); err != nil && !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
	if _, err := other.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("late connection survived shutdown: %v", err)
	}
}
