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
		resp, err = c.do(ctx, http.MethodPost, "/api/sessions", map[string]any{"name": c.Session, "start": true})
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
