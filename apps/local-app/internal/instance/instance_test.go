package instance

import (
	"errors"
	"net"
	"net/http"
	"testing"
)

func TestSecondAcquireFails(t *testing.T) {
	dir := t.TempDir()
	l1, err := Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Acquire(dir); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("expected ErrAlreadyRunning, got %v", err)
	}
	l1.Release()
	l2, err := Acquire(dir)
	if err != nil {
		t.Fatalf("lock should be free after release: %v", err)
	}
	l2.Release()
}

func TestActivateExisting(t *testing.T) {
	dir := t.TempDir()
	l, err := Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()

	activated := make(chan struct{}, 1)
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-WASync-Instance-Secret") != l.Secret {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		activated <- struct{}{}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer ln.Close()
	if err := l.Publish("127.0.0.1", ln.Addr().(*net.TCPAddr).Port); err != nil {
		t.Fatal(err)
	}
	if err := ActivateExisting(dir); err != nil {
		t.Fatal(err)
	}
	select {
	case <-activated:
	default:
		t.Fatal("primary was not activated")
	}
}
