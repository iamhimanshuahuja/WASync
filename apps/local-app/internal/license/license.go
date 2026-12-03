// Package license authorizes message sending against the central control
// plane (Supabase). The queue reserves quota before every send and settles the
// reservation afterwards, so quota is enforced across every activated device.
//
// Editions:
//   - Community: no cloud configured. Sending is authorized locally with no
//     quota. This is what an open-source build uses.
//   - Cloud: CloudURL configured. Every send needs a live reservation. If the
//     control plane is unreachable, sending pauses (queue preserved).
package license

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

var (
	ErrExpired     = errors.New("license expired")
	ErrQuota       = errors.New("message quota exhausted")
	ErrUnavailable = errors.New("license server unreachable")
	ErrNotActive   = errors.New("device not activated")
)

type Settlement string

const (
	Consumed Settlement = "consumed" // sent, or outcome unknown (conservative)
	Released Settlement = "released" // provably not sent
)

type Authorizer interface {
	// Reserve authorizes one message. The returned id is stored with the
	// message so the reservation can be settled after a crash.
	Reserve(ctx context.Context, idempotencyKey string) (reservationID string, err error)
	Settle(ctx context.Context, reservationID string, s Settlement) error
	Edition() string
}

// Community authorizes everything locally.
type Community struct{}

func (Community) Reserve(context.Context, string) (string, error)  { return "", nil }
func (Community) Settle(context.Context, string, Settlement) error { return nil }
func (Community) Edition() string                                  { return "community" }

// Cloud talks to the Supabase edge functions in supabase/functions.
type Cloud struct {
	BaseURL     string // https://<project>.supabase.co/functions/v1
	DeviceToken string // issued at activation, kept in the OS keychain
	HTTP        *http.Client
}

func NewCloud(baseURL, deviceToken string) *Cloud {
	return &Cloud{BaseURL: strings.TrimRight(baseURL, "/"), DeviceToken: deviceToken,
		HTTP: &http.Client{Timeout: 15 * time.Second}}
}

func (c *Cloud) Edition() string { return "cloud" }

func (c *Cloud) post(ctx context.Context, fn string, in, out any) error {
	if c.DeviceToken == "" {
		return ErrNotActive
	}
	b, _ := json.Marshal(in)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/"+fn, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.DeviceToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	var body struct {
		Error string `json:"error"`
	}
	if resp.StatusCode >= 300 {
		_ = json.NewDecoder(resp.Body).Decode(&body)
		switch body.Error {
		case "license_expired":
			return ErrExpired
		case "quota_exhausted":
			return ErrQuota
		case "device_not_active":
			return ErrNotActive
		}
		if resp.StatusCode >= 500 {
			return fmt.Errorf("%w: HTTP %d", ErrUnavailable, resp.StatusCode)
		}
		return fmt.Errorf("license server: HTTP %d %s", resp.StatusCode, body.Error)
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

func (c *Cloud) Reserve(ctx context.Context, key string) (string, error) {
	var out struct {
		ReservationID string `json:"reservationId"`
	}
	if err := c.post(ctx, "reserve-quota", map[string]any{"idempotencyKey": key, "count": 1}, &out); err != nil {
		return "", err
	}
	return out.ReservationID, nil
}

func (c *Cloud) Settle(ctx context.Context, id string, s Settlement) error {
	if id == "" {
		return nil
	}
	return c.post(ctx, "settle-quota", map[string]any{"reservationId": id, "result": s}, nil)
}
