package waha

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSendTextSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/sendText" || r.Header.Get("X-Api-Key") != "k" {
			w.WriteHeader(400)
			return
		}
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		if body["chatId"] != "919876543210@c.us" || body["session"] != "default" {
			w.WriteHeader(400)
			return
		}
		w.Write([]byte(`{"id":{"_serialized":"true_919876543210@c.us_ABC"}}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "default", "k")
	id, err := c.SendText(context.Background(), ChatID("+919876543210"), "hi", "x")
	if err != nil || id != "true_919876543210@c.us_ABC" {
		t.Fatalf("id=%q err=%v", id, err)
	}
}

func outcomeOf(t *testing.T, err error) Outcome {
	t.Helper()
	var se *SendError
	if !errors.As(err, &se) {
		t.Fatalf("expected SendError, got %v", err)
	}
	return se.Outcome
}

func TestClassification(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   Outcome
	}{{422, Permanent}, {401, Permanent}, {429, NotSent}, {500, Unknown}, {502, Unknown}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status) }))
		_, err := New(srv.URL, "default", "").SendText(context.Background(), "1@c.us", "x", "k")
		if got := outcomeOf(t, err); got != tc.want {
			t.Errorf("HTTP %d: got %s want %s", tc.status, got, tc.want)
		}
		srv.Close()
	}
}

func TestConnectionRefusedIsNotSent(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	_, err := New("http://"+addr, "default", "").SendText(context.Background(), "1@c.us", "x", "k")
	if got := outcomeOf(t, err); got != NotSent {
		t.Fatalf("got %s", got)
	}
}
