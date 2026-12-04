package waha

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// fakeWAHA keeps one session's state like WAHA does.
func fakeWAHA(t *testing.T) (*httptest.Server, *[]string) {
	var mu sync.Mutex
	state := ""
	calls := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		*calls = append(*calls, r.Method+" "+r.URL.Path)
		if r.URL.Path == "/scan" { // test hook: the phone scanned the code
			state = SessionWorking
			return
		}
		if r.Header.Get("X-Api-Key") != "k" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/sessions/acme-1":
			if state == "" {
				w.WriteHeader(404)
				return
			}
			out := map[string]any{"name": "acme-1", "status": state}
			if state == SessionWorking {
				out["me"] = map[string]string{"id": "919413232225@c.us", "pushName": "Acme"}
			}
			json.NewEncoder(w).Encode(out)
		case r.Method == "POST" && r.URL.Path == "/api/sessions":
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			if b["name"] != "acme-1" || b["start"] != true {
				t.Errorf("create body %v", b)
			}
			state = SessionScanQR
			w.WriteHeader(201)
		case r.Method == "GET" && r.URL.Path == "/api/acme-1/auth/qr":
			json.NewEncoder(w).Encode(map[string]string{"mimetype": "image/png", "data": "iVBORw0KGgo="})
		case r.Method == "POST" && r.URL.Path == "/api/sessions/acme-1/logout":
			state = SessionScanQR
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, calls
}

func TestSessionSetupFlow(t *testing.T) {
	srv, calls := fakeWAHA(t)
	c := New(srv.URL, "acme-1", "k")
	ctx := context.Background()
	st, err := c.Status(ctx)
	if err != nil || st.Status != SessionMissing || !st.Configured {
		t.Fatalf("%+v %v", st, err)
	}
	if st, err = c.Connect(ctx); err != nil || st.Status != SessionScanQR {
		t.Fatalf("connect %+v %v", st, err)
	}
	q, err := c.QRCode(ctx)
	if err != nil || q.MimeType != "image/png" || q.Data == "" {
		t.Fatalf("qr %+v %v", q, err)
	}
	http.Post(srv.URL+"/scan", "", nil)
	st, _ = c.Status(ctx)
	if st.Status != SessionWorking || st.Phone != "+919413232225" || st.Name != "Acme" {
		t.Fatalf("linked %+v", st)
	}
	// connecting again does nothing
	n := len(*calls)
	c.Connect(ctx)
	if len(*calls) != n+1 {
		t.Fatalf("reconnect made extra calls: %v", (*calls)[n:])
	}
	if err := c.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := New(srv.URL, "acme-1", "bad").Status(ctx); err == nil {
		t.Fatal("expected auth error")
	}
}
