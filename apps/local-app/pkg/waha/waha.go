// Package waha is a minimal client for the WAHA (WhatsApp HTTP API) server.
//
// The important part is error classification. The queue must never resend a
// message that might already have been delivered, so every failure is mapped
// to one of three outcomes:
//
//	NotSent   - the request provably did not reach WAHA (dial/DNS failure,
//	            429 rate limit). Safe to retry.
//	Permanent - WAHA rejected the request (4xx). Retrying will not help.
//	Unknown   - the request may have been processed (timeout after write,
//	            5xx, unreadable response). Never retried automatically.
package waha

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Outcome int

const (
	NotSent Outcome = iota + 1
	Permanent
	Unknown
)

func (o Outcome) String() string {
	switch o {
	case NotSent:
		return "not_sent"
	case Permanent:
		return "permanent"
	case Unknown:
		return "unknown"
	}
	return "invalid"
}

type SendError struct {
	Outcome Outcome
	Status  int
	Err     error
}

func (e *SendError) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("waha %s (HTTP %d): %v", e.Outcome, e.Status, e.Err)
	}
	return fmt.Sprintf("waha %s: %v", e.Outcome, e.Err)
}
func (e *SendError) Unwrap() error { return e.Err }

// Sender is what the queue depends on; tests use a fake.
type Sender interface {
	SendText(ctx context.Context, chatID, text, idempotencyKey string) (messageID string, err error)
	SendImage(ctx context.Context, chatID, caption string, img Media, idempotencyKey string) (messageID string, err error)
	Ping(ctx context.Context) error
}

// Media is a file sent inline (base64) to WAHA.
type Media struct {
	FileName string
	MimeType string
	Data     []byte
}

type Client struct {
	BaseURL string
	Session string
	APIKey  string // from OS keychain, never sent to the browser
	HTTP    *http.Client
	// Webhook, if set, is where WAHA reports incoming messages.
	Webhook *Webhook
}

func New(baseURL, session, apiKey string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Session: session,
		APIKey:  apiKey,
		HTTP:    &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *Client) do(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rdr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.APIKey != "" {
		req.Header.Set("X-Api-Key", c.APIKey)
	}
	return c.HTTP.Do(req)
}

// SendText calls POST /api/sendText.
func (c *Client) SendText(ctx context.Context, chatID, text, _ string) (string, error) {
	resp, err := c.do(ctx, http.MethodPost, "/api/sendText", map[string]string{
		"session": c.Session, "chatId": chatID, "text": text,
	})
	return result(resp, err)
}

// SendImage calls POST /api/sendImage with the file inline as base64 and the
// text as caption. Some WAHA editions only send media in WAHA Plus; WAHA
// then answers 4xx and the message is marked failed with WAHA's reason.
func (c *Client) SendImage(ctx context.Context, chatID, caption string, img Media, _ string) (string, error) {
	resp, err := c.do(ctx, http.MethodPost, "/api/sendImage", map[string]any{
		"session": c.Session, "chatId": chatID, "caption": caption,
		"file": map[string]string{
			"mimetype": img.MimeType, "filename": img.FileName,
			"data": base64.StdEncoding.EncodeToString(img.Data),
		},
	})
	return result(resp, err)
}

// result classifies a send response (see the package comment).
func result(resp *http.Response, err error) (string, error) {
	if err != nil {
		return "", &SendError{Outcome: classifyTransport(err), Err: err}
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return "", &SendError{Outcome: NotSent, Status: resp.StatusCode, Err: errors.New("rate limited")}
	case resp.StatusCode >= 400 && resp.StatusCode < 500:
		return "", &SendError{Outcome: Permanent, Status: resp.StatusCode, Err: errors.New(snippet(raw))}
	case resp.StatusCode >= 500:
		return "", &SendError{Outcome: Unknown, Status: resp.StatusCode, Err: errors.New(snippet(raw))}
	}
	if readErr != nil {
		return "", &SendError{Outcome: Unknown, Status: resp.StatusCode, Err: readErr}
	}
	var out struct {
		ID any `json:"id"`
	}
	_ = json.Unmarshal(raw, &out)
	switch v := out.ID.(type) {
	case string:
		return v, nil
	case map[string]any:
		if s, ok := v["_serialized"].(string); ok {
			return s, nil
		}
	}
	return "", nil
}

// Ping checks that the configured WAHA session is connected.
func (c *Client) Ping(ctx context.Context) error {
	resp, err := c.do(ctx, http.MethodGet, "/api/sessions/"+url.PathEscape(c.Session), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("waha session check: HTTP %d", resp.StatusCode)
	}
	var s struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
		return err
	}
	if s.Status != "WORKING" {
		return fmt.Errorf("waha session %q is %s", c.Session, s.Status)
	}
	return nil
}

// classifyTransport decides whether a transport error happened before the
// request could have reached the server.
func classifyTransport(err error) Outcome {
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		return NotSent
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return NotSent
	}
	if strings.Contains(err.Error(), "connection refused") {
		return NotSent
	}
	return Unknown
}

func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

// ChatID converts an E.164 number (+919876543210) to a WAHA chat id.
func ChatID(e164 string) string {
	return strings.TrimPrefix(e164, "+") + "@c.us"
}
