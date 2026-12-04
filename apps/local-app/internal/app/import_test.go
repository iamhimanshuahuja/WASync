package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/config"
)

// A 1x1 PNG.
var tinyPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")

func (c *client) upload(path, fileName string, data []byte) (int, map[string]any) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", fileName)
	fw.Write(data)
	mw.Close()
	req, _ := http.NewRequest("POST", c.base+path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", c.base)
	req.Header.Set("X-WASync-CSRF", c.csrf)
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

type wahaCall struct {
	Path    string
	ChatID  string `json:"chatId"`
	Text    string `json:"text"`
	Caption string `json:"caption"`
	File    struct {
		Mimetype string `json:"mimetype"`
		Data     string `json:"data"`
	} `json:"file"`
}

func fakeWAHA(t *testing.T) (*httptest.Server, func() []wahaCall) {
	var mu sync.Mutex
	var calls []wahaCall
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/sessions/") { // linked number
			w.Write([]byte(`{"name":"default","status":"WORKING","me":{"id":"919413232225@c.us","pushName":"Shop"}}`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		var c wahaCall
		json.Unmarshal(b, &c)
		c.Path = r.URL.Path
		mu.Lock()
		calls = append(calls, c)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":{"_serialized":"true_x_` + c.ChatID + `"}}`))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []wahaCall { mu.Lock(); defer mu.Unlock(); return append([]wahaCall(nil), calls...) }
}

// CSV import with extra columns as attributes, image upload, test message
// with image and a campaign that sends the image with a per-contact caption.
func TestImportTestMessageAndImageCampaign(t *testing.T) {
	waha, calls := fakeWAHA(t)
	dir := t.TempDir()
	writeSettings(t, dir, freePort(t), true)
	o := &opened{}
	a := start(t, dir, o)
	if _, err := a.Settings.Update(func(s *config.Settings) { s.WAHABaseURL = waha.URL }); err != nil {
		t.Fatal(err)
	}
	c := signIn(t, o.last())

	csv := "Name,Mobile,City\nAsha,98765 43210,Pune\nRavi,+44 7700 900123,London\nBad,12,X\n"
	code, sheet := c.upload("/api/import/parse", "contacts.csv", []byte(csv))
	if code != 200 || sheet["total"].(float64) != 3 || len(sheet["headers"].([]any)) != 3 {
		t.Fatalf("parse: %d %v", code, sheet)
	}
	if code, e := c.upload("/api/import/parse", "old.xls", []byte("x")); code != 400 {
		t.Fatalf("xls must be refused: %d %v", code, e)
	}

	if code, e := c.upload("/api/attachments", "doc.pdf", []byte("%PDF-1.4 not an image")); code != 400 {
		t.Fatalf("non-image accepted: %d %v", code, e)
	}
	code, att := c.upload("/api/attachments", "logo.png", tinyPNG)
	if code != 201 || att["mimeType"] != "image/png" {
		t.Fatalf("upload image: %d %v", code, att)
	}
	attID := int64(att["id"].(float64))
	resp := c.do("GET", "/api/attachments/"+jsonNum(attID), nil, false)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("serve attachment: %s %s", resp.Status, resp.Header.Get("Content-Type"))
	}
	resp.Body.Close()

	var list struct{ ID int64 }
	c.json("POST", "/api/lists", map[string]string{"name": "L"}, &list)
	var imp struct {
		Imported int
		Errors   []struct{ Index int }
	}
	contacts := []map[string]any{
		{"phone": "98765 43210", "name": "Asha", "attributes": map[string]string{"city": "Pune"}},
		{"phone": "+44 7700 900123", "name": "Ravi", "attributes": map[string]string{"city": "London"}},
		{"phone": "12", "name": "Bad"},
	}
	if code := c.json("POST", "/api/lists/"+jsonNum(list.ID)+"/contacts", map[string]any{"consentSource": "form", "contacts": contacts, "defaultCountryCode": "91"}, &imp); code != 200 || imp.Imported != 2 || len(imp.Errors) != 1 || imp.Errors[0].Index != 2 {
		t.Fatalf("import: %d %+v", code, imp)
	}

	// WhatsApp setup page: the session is linked to a number.
	var wa struct {
		Configured    bool
		Status, Phone string
	}
	if code := c.json("GET", "/api/whatsapp", nil, &wa); code != 200 || !wa.Configured || wa.Status != "WORKING" || wa.Phone != "+919413232225" {
		t.Fatalf("whatsapp: %d %+v", code, wa)
	}

	body := "Hi {{name}} from {{attr.city}}"
	var test struct{ To, Text string }
	if code := c.json("POST", "/api/test-message", map[string]any{"phone": "09999 888777", "defaultCountryCode": "91", "body": body,
		"name": "Asha", "attributes": map[string]string{"city": "Pune"}, "attachmentId": attID}, &test); code != 200 || test.To != "+919999888777" || test.Text != "Hi Asha from Pune" {
		t.Fatalf("test message: %d %+v", code, test)
	}
	got := calls()
	if len(got) != 1 || got[0].Path != "/api/sendImage" || got[0].ChatID != "919999888777@c.us" || got[0].Caption != "Hi Asha from Pune" || got[0].File.Mimetype != "image/png" {
		t.Fatalf("test call: %+v", got)
	}

	var tpl struct{ ID int64 }
	c.json("POST", "/api/templates", map[string]string{"name": "T", "body": body}, &tpl)
	var camp struct {
		ID           int64
		AttachmentID int64 `json:"attachmentId"`
	}
	if code := c.json("POST", "/api/campaigns", map[string]any{"name": "C", "listId": list.ID, "templateId": tpl.ID, "mode": "local", "attachmentId": attID}, &camp); code != 201 && code != 200 || camp.AttachmentID != attID {
		t.Fatalf("create campaign: %d %+v", code, camp)
	}
	var page struct {
		Total int
		Items []struct{ Phone, Name, Status string }
	}
	if code := c.json("GET", "/api/campaigns/"+jsonNum(camp.ID)+"/recipients", nil, &page); code != 200 || page.Total != 2 || page.Items[0].Status != "draft" {
		t.Fatalf("draft recipients: %d %+v", code, page)
	}
	if code := c.json("POST", "/api/campaigns/"+jsonNum(camp.ID)+"/start", nil, nil); code != 200 {
		t.Fatalf("start: %d", code)
	}
	deadline := time.Now().Add(10 * time.Second)
	for len(calls()) < 3 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	got = calls()
	if len(got) != 3 {
		t.Fatalf("campaign sends: %+v", got)
	}
	time.Sleep(200 * time.Millisecond) // let the worker record the last send
	if code := c.json("GET", "/api/campaigns/"+jsonNum(camp.ID)+"/recipients?status=sent&q=Ravi", nil, &page); code != 200 || page.Total != 1 || page.Items[0].Phone != "+447700900123" || page.Items[0].Status != "sent" {
		t.Fatalf("sent recipients: %d %+v", code, page)
	}
	captions := map[string]string{}
	for _, g := range got[1:] {
		if g.Path != "/api/sendImage" || g.File.Data == "" {
			t.Fatalf("campaign must send the image: %+v", g)
		}
		captions[g.ChatID] = g.Caption
	}
	if captions["919876543210@c.us"] != "Hi Asha from Pune" || captions["447700900123@c.us"] != "Hi Ravi from London" {
		t.Fatalf("captions: %v", captions)
	}
}

func jsonNum(n int64) string { b, _ := json.Marshal(n); return string(b) }
