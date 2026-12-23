package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/store"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/pkg/message"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/pkg/waha"
)

// People opt out by replying STOP. The workspace's WAHA session calls
// /api/hooks/waha/{ws} for every incoming message; the text is only compared
// with the keywords, never stored or logged.

// hook is the workspace's webhook, nil when the service has no public address.
func (d *Deps) hook(ws string) *waha.Webhook {
	if d.PublicURL == "" {
		return nil
	}
	m := hmac.New(sha256.New, d.MediaSecret)
	io.WriteString(m, "waha-hook|"+ws)
	return &waha.Webhook{URL: strings.TrimRight(d.PublicURL, "/") + "/api/hooks/waha/" + ws, Key: hex.EncodeToString(m.Sum(nil))}
}

func (d *Deps) incoming(w http.ResponseWriter, r *http.Request) {
	ws := r.PathValue("ws")
	hook := d.hook(ws)
	if hook == nil {
		writeErr(w, 404, "not found")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil {
		writeErr(w, 413, "too large")
		return
	}
	m := hmac.New(sha512.New, []byte(hook.Key))
	m.Write(body)
	sig, err := hex.DecodeString(r.Header.Get("X-Webhook-Hmac"))
	if err != nil || !hmac.Equal(sig, m.Sum(nil)) {
		writeErr(w, 401, "bad signature")
		return
	}
	var e struct {
		Event   string `json:"event"`
		Payload struct {
			From   string `json:"from"`
			FromMe bool   `json:"fromMe"`
			Body   string `json:"body"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(body, &e); err != nil {
		writeErr(w, 400, "invalid JSON")
		return
	}
	reply := message.ClassifyReply(e.Payload.Body)
	if e.Event != "message" || e.Payload.FromMe || reply == message.ReplyOther {
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	c, err := d.Store.WAHA(r.Context(), ws)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	phone, err := c.PhoneOf(r.Context(), e.Payload.From)
	if err != nil { // an error status makes WAHA try again
		d.Log.Error("opt-out reply: look up sender", "workspace", ws, "err", err)
		writeErr(w, 502, "could not look up the sender")
		return
	}
	if phone == "" {
		if strings.HasSuffix(e.Payload.From, "@lid") {
			d.Log.Warn("opt-out reply from a number WhatsApp hides; not applied", "workspace", ws)
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	if reply == message.ReplyStop {
		_, err = d.Store.ReplyStop(r.Context(), ws, phone)
	} else {
		_, err = d.Store.ReplyStart(r.Context(), ws, phone)
	}
	respond(w, 200, map[string]bool{"ok": true}, err)
}

// optOuts lists blocked numbers and says whether STOP replies are handled:
// on, off (can be turned on), or unavailable.
func (d *Deps) optOuts(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	page, err := d.Store.OptOuts(r.Context(), wsID(r), limit)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	automatic := "unavailable"
	if hook := d.hook(wsID(r)); hook != nil {
		if c, err := d.Store.WAHA(r.Context(), wsID(r)); err == nil {
			c.Webhook = hook
			if on, err := c.HasWebhook(r.Context()); err == nil && on {
				automatic = "on"
			} else if err == nil {
				automatic = "off"
			}
		}
	}
	writeJSON(w, 200, map[string]any{"automatic": automatic, "total": page.Total, "items": page.Items})
}

// optOutsOn makes the workspace's existing WhatsApp session report replies.
// New sessions do from the start.
func (d *Deps) optOutsOn(w http.ResponseWriter, r *http.Request) {
	c, err := d.Store.WAHA(r.Context(), wsID(r))
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	if c.Webhook = d.hook(wsID(r)); c.Webhook == nil {
		writeErr(w, 409, "this server has no public address set (WASYNC_PUBLIC_URL)")
		return
	}
	// WAHA restarts the session; a message in flight would end up unknown.
	err = d.Store.WhileNotSending(r.Context(), wsID(r), func() error { return c.AddWebhook(r.Context()) })
	switch {
	case errors.Is(err, store.ErrSending):
		writeErr(w, 409, err.Error())
	case err != nil:
		writeErr(w, 502, err.Error())
	default:
		d.optOuts(w, r)
	}
}

func (d *Deps) removeOptOut(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Phone string `json:"phone"`
	}
	if decode(w, r, &in) {
		respond(w, 200, map[string]bool{"ok": true}, d.Store.RemoveOptOut(r.Context(), wsID(r), in.Phone))
	}
}
