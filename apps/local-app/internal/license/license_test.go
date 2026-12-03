package license

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCloudErrorMapping(t *testing.T) {
	for code, want := range map[string]error{
		"license_expired": ErrExpired, "quota_exhausted": ErrQuota, "device_not_active": ErrNotActive,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(403)
			w.Write([]byte(`{"error":"` + code + `"}`))
		}))
		_, err := NewCloud(srv.URL, "tok").Reserve(context.Background(), "k")
		if !errors.Is(err, want) {
			t.Errorf("%s: got %v", code, err)
		}
		srv.Close()
	}
}

func TestCloudUnreachable(t *testing.T) {
	_, err := NewCloud("http://127.0.0.1:1", "tok").Reserve(context.Background(), "k")
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
}

func TestCloudReserveOK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		w.Write([]byte(`{"reservationId":"r1"}`))
	}))
	defer srv.Close()
	id, err := NewCloud(srv.URL, "tok").Reserve(context.Background(), "k")
	if err != nil || id != "r1" {
		t.Fatalf("id=%q err=%v", id, err)
	}
}
