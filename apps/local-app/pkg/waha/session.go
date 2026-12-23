package waha

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Session states as WAHA reports them, plus Missing when the session doesn't
// exist on the server yet.
const (
	SessionMissing  = "MISSING"
	SessionStopped  = "STOPPED"
	SessionStarting = "STARTING"
	SessionScanQR   = "SCAN_QR_CODE"
	SessionWorking  = "WORKING"
	SessionFailed   = "FAILED"
)

// Connection is what the app shows on its WhatsApp page. It never contains
// the WAHA API key.
type Connection struct {
	Configured bool   `json:"configured"` // a WAHA server is set for this workspace
	Session    string `json:"session"`
	Status     string `json:"status"`
	Phone      string `json:"phone,omitempty"` // +91..., once linked
	Name       string `json:"name,omitempty"`  // WhatsApp profile name
	Error      string `json:"error,omitempty"`
}

// QR is a PNG of the code to scan in WhatsApp > Linked devices.
type QR struct {
	MimeType string `json:"mimetype"`
	Data     string `json:"data"` // base64
}

var ErrNoSession = errors.New("no WhatsApp session name configured")

func (c *Client) sessionPath() string { return "/api/sessions/" + url.PathEscape(c.Session) }

func apiError(resp *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	var m struct {
		Message any `json:"message"`
		Error   any `json:"error"`
	}
	msg := snippet(b)
	if json.Unmarshal(b, &m) == nil {
		if m.Message != nil {
			msg = fmt.Sprint(m.Message)
		} else if m.Error != nil {
			msg = fmt.Sprint(m.Error)
		}
	}
	return fmt.Errorf("WhatsApp server: %s (%s)", msg, resp.Status)
}

// Status reports the session's state and linked number.
func (c *Client) Status(ctx context.Context) (Connection, error) {
	out := Connection{Configured: c.BaseURL != "", Session: c.Session, Status: SessionMissing}
	if c.Session == "" {
		return out, ErrNoSession
	}
	resp, err := c.do(ctx, http.MethodGet, c.sessionPath(), nil)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return out, nil
	}
	if resp.StatusCode != http.StatusOK {
		return out, apiError(resp)
	}
	var s struct {
		Status string `json:"status"`
		Me     *struct {
			ID       string `json:"id"`
			PushName string `json:"pushName"`
		} `json:"me"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
		return out, err
	}
	out.Status = s.Status
	if s.Me != nil && s.Status == SessionWorking {
		if n, ok := strings.CutSuffix(s.Me.ID, "@c.us"); ok {
			out.Phone = "+" + n
		}
		out.Name = s.Me.PushName
	}
	return out, nil
}

// Connect creates the session if it doesn't exist and starts it. Calling it
// again is harmless (WAHA's start is idempotent).
func (c *Client) Connect(ctx context.Context) (Connection, error) {
	st, err := c.Status(ctx)
	if err != nil {
		return st, err
	}
	var resp *http.Response
	switch st.Status {
	case SessionMissing:
		resp, err = c.do(ctx, http.MethodPost, "/api/sessions", c.newSession())
	case SessionStopped, SessionFailed:
		resp, err = c.do(ctx, http.MethodPost, c.sessionPath()+"/start", nil)
	default:
		return st, nil
	}
	if err != nil {
		return st, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return st, apiError(resp)
	}
	return c.Status(ctx)
}

// Webhook is an address WAHA calls for each incoming message, signed with Key
// (HMAC-SHA512 of the body in X-Webhook-Hmac).
type Webhook struct {
	URL string
	Key string
}

func (h Webhook) config() map[string]any {
	return map[string]any{
		"url": h.URL, "events": []string{"message"}, "hmac": map[string]any{"key": h.Key},
		"retries": map[string]any{"policy": "constant", "delaySeconds": 5, "attempts": 10},
	}
}

func (c *Client) newSession() map[string]any {
	s := map[string]any{"name": c.Session, "start": true}
	if c.Webhook != nil {
		s["config"] = map[string]any{"webhooks": []any{c.Webhook.config()}}
	}
	return s
}

// sessionConfig returns the session's configuration and whether it already
// calls c.Webhook.
func (c *Client) sessionConfig(ctx context.Context) (cfg map[string]any, hooked bool, err error) {
	resp, err := c.do(ctx, http.MethodGet, c.sessionPath(), nil)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false, apiError(resp)
	}
	var s struct {
		Config map[string]any `json:"config"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
		return nil, false, err
	}
	hooks, _ := s.Config["webhooks"].([]any)
	for _, h := range hooks {
		if m, ok := h.(map[string]any); ok && c.Webhook != nil && m["url"] == c.Webhook.URL {
			hooked = true
		}
	}
	return s.Config, hooked, nil
}

// HasWebhook reports whether the session already calls c.Webhook.
func (c *Client) HasWebhook(ctx context.Context) (bool, error) {
	_, ok, err := c.sessionConfig(ctx)
	return ok, err
}

// AddWebhook adds c.Webhook to an existing session, keeping the rest of its
// configuration. WAHA restarts the session for this; the phone stays linked.
func (c *Client) AddWebhook(ctx context.Context) error {
	cfg, ok, err := c.sessionConfig(ctx)
	if err != nil || ok {
		return err
	}
	next := map[string]any{} // WAHA replaces the whole configuration
	for k, v := range cfg {
		if v != nil {
			next[k] = v
		}
	}
	hooks, _ := next["webhooks"].([]any)
	next["webhooks"] = append(hooks, c.Webhook.config())
	resp, err := c.do(ctx, http.MethodPut, c.sessionPath(), map[string]any{"name": c.Session, "config": next})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return apiError(resp)
	}
	return nil
}

// PhoneOf turns the sender of an incoming message into an E.164 number.
// WhatsApp often hides the number behind a "...@lid" id; WAHA can usually
// look it up. Empty if it can't, or if the sender isn't a person.
func (c *Client) PhoneOf(ctx context.Context, from string) (string, error) {
	if lid, ok := strings.CutSuffix(from, "@lid"); ok {
		resp, err := c.do(ctx, http.MethodGet, "/api/"+url.PathEscape(c.Session)+"/lids/"+url.PathEscape(lid), nil)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", apiError(resp)
		}
		var m struct {
			PN string `json:"pn"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
			return "", err
		}
		from = m.PN
	}
	n, isUser := strings.CutSuffix(from, "@c.us")
	if !isUser {
		n, isUser = strings.CutSuffix(from, "@s.whatsapp.net")
	}
	n, _, _ = strings.Cut(n, ":") // device suffix
	if !isUser || n == "" || strings.Trim(n, "0123456789") != "" {
		return "", nil
	}
	return "+" + n, nil
}

// QRCode returns the current QR code while the session waits for a scan.
func (c *Client) QRCode(ctx context.Context) (QR, error) {
	var q QR
	if c.Session == "" {
		return q, ErrNoSession
	}
	resp, err := c.do(ctx, http.MethodGet, "/api/"+url.PathEscape(c.Session)+"/auth/qr?format=image", nil)
	if err != nil {
		return q, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return q, apiError(resp)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return q, err
	}
	// With Accept: application/json WAHA answers {mimetype, data}; some
	// versions send the PNG itself.
	if json.Unmarshal(body, &q) == nil && q.Data != "" {
		return q, nil
	}
	return QR{MimeType: "image/png", Data: base64.StdEncoding.EncodeToString(body)}, nil
}

// Logout unlinks the phone; the session stays and shows a new QR code.
func (c *Client) Logout(ctx context.Context) error {
	if c.Session == "" {
		return ErrNoSession
	}
	resp, err := c.do(ctx, http.MethodPost, c.sessionPath()+"/logout", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return apiError(resp)
	}
	return nil
}
