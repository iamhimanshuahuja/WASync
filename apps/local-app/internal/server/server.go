// Package server owns the loopback HTTP listener and safe port changes.
//
// The listener is bound directly (no check-then-bind race). When the preferred
// port is taken and auto-selection is enabled, it binds port 0 and the OS
// picks a free port. Rebinding brings the new listener up before the old one is
// shut down, so the dashboard is never unreachable and the queue worker, which
// is independent of HTTP, is never touched.
package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

var ErrPortInUse = errors.New("port is already in use")

// Bind listens on host:preferred, falling back to an OS-assigned port when
// autoSelect is true. It returns the listener and whether fallback happened.
func Bind(host string, preferred int, autoSelect bool) (net.Listener, bool, error) {
	ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(preferred)))
	if err == nil {
		return ln, false, nil
	}
	if !isAddrInUse(err) {
		return nil, false, err
	}
	if !autoSelect {
		return nil, false, fmt.Errorf("%w: %s:%d (automatic port selection is disabled; choose another port in settings)", ErrPortInUse, host, preferred)
	}
	ln, err = net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		return nil, false, err
	}
	return ln, true, nil
}

func PortOf(ln net.Listener) int { return ln.Addr().(*net.TCPAddr).Port }

// Server serves one handler on exactly one active listener at a time.
type Server struct {
	mu       sync.Mutex
	handler  http.Handler
	host     string
	srv      *http.Server
	ln       net.Listener
	started  time.Time
	fellBack bool
	onChange []func(port int)
}

func New(host string, h http.Handler) *Server {
	return &Server{host: host, handler: h}
}

// Start binds and serves. Non-blocking.
func (s *Server) Start(preferred int, autoSelect bool) error {
	ln, fellBack, err := Bind(s.host, preferred, autoSelect)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.started = time.Now()
	s.fellBack = fellBack
	s.serveLocked(ln)
	s.mu.Unlock()
	s.notify(PortOf(ln))
	return nil
}

func (s *Server) serveLocked(ln net.Listener) {
	srv := &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	s.srv, s.ln = srv, ln
	go func() { _ = srv.Serve(ln) }()
}

// Rebind moves to a new port. The new listener is bound first; if that fails
// the existing listener is kept and an error is returned. The old server is
// drained gracefully in the background (in-flight requests finish, SSE
// streams close and the browser reconnects to the new URL).
func (s *Server) Rebind(port int) (int, error) {
	ln, err := net.Listen("tcp", net.JoinHostPort(s.host, strconv.Itoa(port)))
	if err != nil {
		if isAddrInUse(err) {
			return s.Port(), fmt.Errorf("%w: %d", ErrPortInUse, port)
		}
		return s.Port(), err
	}
	s.mu.Lock()
	old := s.srv
	s.fellBack = false
	s.serveLocked(ln)
	s.mu.Unlock()
	newPort := PortOf(ln)
	s.notify(newPort)
	if old != nil {
		go func() {
			// Give the API response announcing the new URL time to reach the client.
			time.Sleep(750 * time.Millisecond)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = old.Shutdown(ctx)
		}()
	}
	return newPort, nil
}

func (s *Server) Port() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil {
		return 0
	}
	return PortOf(s.ln)
}

func (s *Server) Host() string { return s.host }

func (s *Server) URL() string {
	return "http://" + net.JoinHostPort(s.host, strconv.Itoa(s.Port()))
}

func (s *Server) FellBack() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fellBack
}

func (s *Server) StartedAt() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.started
}

// OnPortChange registers a callback (instance file, tray label, ...).
func (s *Server) OnPortChange(fn func(port int)) {
	s.mu.Lock()
	s.onChange = append(s.onChange, fn)
	s.mu.Unlock()
}

func (s *Server) notify(port int) {
	s.mu.Lock()
	fns := append([]func(int){}, s.onChange...)
	s.mu.Unlock()
	for _, fn := range fns {
		fn(port)
	}
}

func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	srv := s.srv
	s.mu.Unlock()
	if srv == nil {
		return nil
	}
	return srv.Shutdown(ctx)
}

// Restart closes the current listener and binds again (tray "Restart Local
// Server"). If the preferred port cannot be bound it falls back as at start-up;
// if even that fails it re-binds the previous port.
func (s *Server) Restart(preferred int, autoSelect bool) error {
	prev := s.Port()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	_ = s.Shutdown(ctx)
	cancel()
	if err := s.Start(preferred, autoSelect); err != nil {
		if err2 := s.Start(prev, true); err2 != nil {
			return fmt.Errorf("restart failed: %v (and fallback: %v)", err, err2)
		}
		return err
	}
	return nil
}
