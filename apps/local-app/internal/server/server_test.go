package server

import (
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := PortOf(ln)
	ln.Close()
	return p
}

func TestBindFallsBackWhenOccupied(t *testing.T) {
	blocker, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()
	busy := PortOf(blocker)

	ln, fell, err := Bind("127.0.0.1", busy, true)
	if err != nil {
		t.Fatalf("expected fallback, got %v", err)
	}
	defer ln.Close()
	if !fell || PortOf(ln) == busy {
		t.Fatalf("expected a different OS-assigned port, got %d fell=%v", PortOf(ln), fell)
	}
}

func TestBindErrorsWhenAutoSelectDisabled(t *testing.T) {
	blocker, _ := net.Listen("tcp", "127.0.0.1:0")
	defer blocker.Close()
	_, _, err := Bind("127.0.0.1", PortOf(blocker), false)
	if !errors.Is(err, ErrPortInUse) {
		t.Fatalf("expected ErrPortInUse, got %v", err)
	}
}

func get(t *testing.T, port int) string {
	t.Helper()
	resp, err := http.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

func TestRebindKeepsOldListenerOnFailure(t *testing.T) {
	s := New("127.0.0.1", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	if err := s.Start(freePort(t), true); err != nil {
		t.Fatal(err)
	}
	orig := s.Port()

	blocker, _ := net.Listen("tcp", "127.0.0.1:0")
	defer blocker.Close()
	if _, err := s.Rebind(PortOf(blocker)); !errors.Is(err, ErrPortInUse) {
		t.Fatalf("expected ErrPortInUse, got %v", err)
	}
	if s.Port() != orig || get(t, orig) != "ok" {
		t.Fatal("original listener should still serve")
	}
}

func TestRebindMovesAndShutsDownOld(t *testing.T) {
	s := New("127.0.0.1", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	if err := s.Start(freePort(t), true); err != nil {
		t.Fatal(err)
	}
	old := s.Port()
	var notified int
	s.OnPortChange(func(p int) { notified = p })

	target := freePort(t)
	got, err := s.Rebind(target)
	if err != nil || got != target || notified != target {
		t.Fatalf("rebind: got=%d err=%v notified=%d", got, err, notified)
	}
	if get(t, target) != "ok" {
		t.Fatal("new listener not serving")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(old), 200*time.Millisecond)
		if err != nil {
			return // old listener closed
		}
		c.Close()
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("old listener still accepting connections")
}
