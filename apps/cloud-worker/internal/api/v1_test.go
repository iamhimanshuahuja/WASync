package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/store"
	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/testdb"
	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/worker"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/pkg/waha"
)

// The published contract and the served routes must list the same endpoints.
func TestPublicAPIContract(t *testing.T) {
	raw, err := os.ReadFile("../../../../packages/api-contracts/openapi/public-api.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]struct{ Description string }
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	served := map[string]bool{}
	for _, r := range v1Routes {
		served[r.method+" "+r.path] = true
		op, ok := spec.Paths[r.path][strings.ToLower(r.method)]
		if !ok {
			t.Errorf("%s %s is not in public-api.json", r.method, r.path)
		}
		if r.write != strings.Contains(op.Description, "**full** access") {
			t.Errorf("%s %s: access level differs from public-api.json", r.method, r.path)
		}
	}
	for p, ops := range spec.Paths {
		for m := range ops {
			if !served[strings.ToUpper(m)+" "+p] {
				t.Errorf("%s %s is documented but not served", strings.ToUpper(m), p)
			}
		}
	}
}

func TestLimiter(t *testing.T) {
	l, now := &limiter{}, time.Now()
	for i := range tokenBurst {
		if l.take(1, now) != 0 {
			t.Fatalf("request %d of the burst refused", i)
		}
	}
	if l.take(1, now) <= 0 {
		t.Fatal("over the burst")
	}
	if l.take(2, now) != 0 {
		t.Fatal("tokens must not share a bucket")
	}
	if l.take(1, now.Add(time.Second)) != 0 {
		t.Fatal("refill")
	}
}

func TestAPITokens(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	uid, ws := testdb.Seed(t, pool, 50)
	_, otherWS := testdb.Seed(t, pool, 50)
	var member string
	pool.QueryRow(ctx, `INSERT INTO auth.users VALUES (gen_random_uuid()) RETURNING id::text`).Scan(&member)
	pool.Exec(ctx, `INSERT INTO workspace_members VALUES ($1,$2,'member')`, ws, member)

	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, snd := &store.Store{DB: pool}, &sender{}
	wk := &worker.Worker{DB: pool, Store: st, ID: "t", Log: quiet,
		Sender: func(context.Context, string) (waha.Sender, error) { return snd, nil }}
	srv := httptest.NewServer(Routes(&Deps{Store: st, Worker: wk, Auth: tokens{"owner": uid, "member": member},
		MediaSecret: bytes.Repeat([]byte{7}, 32), StartedAt: time.Now(), Log: quiet}))
	defer srv.Close()
	owner := client{t: t, srv: srv, tok: "owner", ws: ws}
	step := func() { // send the next message without waiting for the pacing delay
		t.Helper()
		pool.Exec(ctx, `UPDATE cloud_workspace_state SET next_send_at=now()`)
		if _, err := wk.Step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	create := func(c client, access string, exp any) (string, client) {
		t.Helper()
		code, out, _ := c.do("POST", "/api/tokens", map[string]any{"name": "Shop", "access": access, "expiresAt": exp})
		if code != 201 {
			t.Fatalf("create token %d %v", code, out)
		}
		return itoa(int(out["token"].(map[string]any)["id"].(float64))), client{t: t, srv: srv, tok: out["secret"].(string)}
	}

	for _, bad := range []map[string]any{{"name": " ", "access": "full"}, {"name": "x", "access": "admin"}, {"name": "x", "access": "full", "expiresAt": 1000}} {
		if code, _, _ := owner.do("POST", "/api/tokens", bad); code != 400 {
			t.Fatalf("accepted %v: %d", bad, code)
		}
	}
	fullID, full := create(owner, "full", nil)
	_, read := create(owner, "read", time.Now().Add(time.Hour).UnixMilli())
	var stored int
	pool.QueryRow(ctx, `SELECT count(*) FROM api_tokens t WHERE t::text LIKE '%'||$1||'%'`, full.tok).Scan(&stored)
	if stored != 0 {
		t.Fatal("the token is stored in plain text")
	}

	// who may call what
	if code, a, _ := full.do("GET", "/api/v1/account", nil); code != 200 || a["workspace"].(map[string]any)["id"] != ws || a["whatsapp"].(map[string]any)["connected"] != false {
		t.Fatalf("account %d %v", code, a)
	}
	for name, tc := range map[string]struct {
		c      client
		method string
		path   string
		want   int
	}{
		"no token":                     {client{t: t, srv: srv}, "GET", "/api/v1/account", 401},
		"unknown token":                {client{t: t, srv: srv, tok: "wsk_nope"}, "GET", "/api/v1/account", 401},
		"sign-in session on v1":        {owner, "GET", "/api/v1/account", 401},
		"API token on the web app API": {client{t: t, srv: srv, tok: full.tok, ws: ws}, "GET", "/api/campaigns", 401},
		"token minting a token":        {full, "POST", "/api/v1/tokens", 404},
		"read token reads":             {read, "GET", "/api/v1/lists", 200},
		"read token writes":            {read, "POST", "/api/v1/lists", 403},
		"dot segments":                 {full, "GET", "/api/v1/lists/..%2ftokens", 404},
	} {
		if code, out, _ := tc.c.do(tc.method, tc.path, map[string]any{"name": "x"}); code != tc.want {
			t.Errorf("%s: %d want %d (%v)", name, code, tc.want, out)
		}
	}
	// the workspace comes from the token, not from a header
	if code, a, _ := (client{t: t, srv: srv, tok: full.tok, ws: otherWS}).do("GET", "/api/v1/account", nil); code != 200 || a["workspace"].(map[string]any)["id"] != ws {
		t.Fatalf("workspace header %d %v", code, a)
	}

	// one message, exactly once per key
	sender := full
	send := func(key string, body map[string]any) (int, map[string]any) {
		j, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", srv.URL+"/api/v1/messages", bytes.NewReader(j))
		req.Header.Set("Idempotency-Key", key)
		code, out, _ := sender.send(req)
		return code, out
	}
	hello := map[string]any{"phone": "9876543210", "defaultCountryCode": "91", "name": "Ravi", "body": "Hi {{name}}, due {{due}}", "attributes": map[string]string{"due": "500"}}
	code, m := send("order-1", hello)
	if code != 202 || m["status"] != "pending" || m["body"] != "Hi Ravi, due 500" || m["phone"] != "+919876543210" {
		t.Fatalf("queue %d %v", code, m)
	}
	if code, again := send("order-1", hello); code != 200 || again["id"] != m["id"] {
		t.Fatalf("repeat %d %v", code, again)
	}
	if code, _ := send("order-1", map[string]any{"phone": "+919876543210", "body": "other"}); code != 409 {
		t.Fatalf("key reused: %d", code)
	}
	if code, _ := send("", map[string]any{"phone": "+919876543210"}); code != 400 {
		t.Fatalf("empty message: %d", code)
	}
	if code, _ := send("", map[string]any{"phone": "12", "body": "x"}); code != 400 {
		t.Fatalf("bad phone: %d", code)
	}
	if s, _ := st.Status(ctx, ws, time.UTC); s.Pending != 1 || s.State != "processing" {
		t.Fatalf("status %+v", s)
	}
	step()
	mid := itoa(int(m["id"].(float64)))
	if _, m, _ = full.do("GET", "/api/v1/messages/"+mid, nil); m["status"] != "sent" || m["sentAt"] == nil {
		t.Fatalf("after send %v", m)
	}
	if len(snd.texts) != 1 || snd.texts[0] != "919876543210@c.us|Hi Ravi, due 500" {
		t.Fatalf("sent %v", snd.texts)
	}
	step()
	if len(snd.texts) != 1 {
		t.Fatal("sent twice")
	}
	if code, _, _ := full.do("POST", "/api/v1/messages/"+mid+"/cancel", nil); code != 409 {
		t.Fatalf("cancel a sent message: %d", code)
	}
	_, m = send("", hello)
	if code, out, _ := full.do("POST", "/api/v1/messages/"+itoa(int(m["id"].(float64)))+"/cancel", nil); code != 200 || out["status"] != "cancelled" {
		t.Fatalf("cancel %d %v", code, out)
	}
	full.do("POST", "/api/v1/suppressions", map[string]any{"phone": "+919000000001", "reason": "stop"})
	_, m = send("", map[string]any{"phone": "+919000000001", "body": "x"})
	step()
	if _, m, _ = full.do("GET", "/api/v1/messages/"+itoa(int(m["id"].(float64))), nil); m["status"] != "skipped" {
		t.Fatalf("suppressed number %v", m)
	}
	pool.Exec(ctx, `INSERT INTO cloud_contacts(workspace_id,phone_e164,opted_out) VALUES($1,'+919000000002',true)`, ws)
	if _, m = send("", map[string]any{"phone": "+919000000002", "body": "x"}); m["status"] != "skipped" {
		t.Fatalf("opted-out contact %v", m)
	}

	// several numbers in one request: one message each, bad ones reported
	// (its own token, to stay under the rate limit)
	bulkID, bulk := create(owner, "full", nil)
	sender = bulk
	many := map[string]any{"phones": []string{"9000000011", "12", "+919000000012", "+91 90000 00011"}, "defaultCountryCode": "91", "body": "Shop closed today"}
	code, q := send("notice-1", many)
	if code != 202 || len(q["messages"].([]any)) != 2 || len(q["errors"].([]any)) != 1 || q["errors"].([]any)[0].(map[string]any)["index"] != 1.0 {
		t.Fatalf("several numbers %d %v", code, q)
	}
	code, q2 := send("notice-1", many)
	if code != 200 || q2["messages"].([]any)[1].(map[string]any)["id"] != q["messages"].([]any)[1].(map[string]any)["id"] {
		t.Fatalf("several numbers, repeated %d %v", code, q2)
	}
	// a reused key queues nothing, not even for the new number listed first
	if code, _ := send("notice-1", map[string]any{"phones": []string{"+919000000013", "+919000000012"}, "body": "Different"}); code != 409 {
		t.Fatalf("several numbers, key reused: %d", code)
	}
	tooMany := make([]string, store.MaxPhones+1)
	for i := range tooMany {
		tooMany[i] = "+919000000011"
	}
	for name, b := range map[string]map[string]any{
		"none": {"phones": []string{}, "body": "x"}, "all bad": {"phones": []string{"1"}, "body": "x"},
		"both": {"phone": "+919000000011", "phones": []string{"+919000000012"}, "body": "x"}, "too many": {"phones": tooMany, "body": "x"},
	} {
		if code, _ := send("", b); code != 400 {
			t.Fatalf("%s: %d", name, code)
		}
	}
	if s, _ := st.Status(ctx, ws, time.UTC); s.Pending != 2 {
		t.Fatalf("pending %+v", s)
	}
	step()
	step()
	if got := strings.Join(snd.texts[1:], ";"); got != "919000000011@c.us|Shop closed today;919000000012@c.us|Shop closed today" {
		t.Fatalf("several numbers sent %s", got)
	}
	snd.texts = snd.texts[:1]
	if _, u, _ := owner.do("GET", "/api/tokens/"+bulkID+"/usage", nil); u["token"].(map[string]any)["messages"].(float64) != 2 {
		t.Fatalf("usage %v", u["token"])
	}
	sender = full

	// a whole campaign through the API, with a single message overtaking it
	_, l, _ := full.do("POST", "/api/v1/lists", map[string]any{"name": "API list"})
	full.do("POST", "/api/v1/lists/"+itoa(int(l["id"].(float64)))+"/contacts", map[string]any{"consentSource": "form",
		"contacts": []map[string]any{{"phone": "+919000000003", "name": "Asha"}, {"phone": "+919000000004", "name": "Bina"}}})
	_, tpl, _ := full.do("POST", "/api/v1/templates", map[string]any{"name": "T", "body": "Hello {{name}}"})
	_, camp, _ := full.do("POST", "/api/v1/campaigns", map[string]any{"name": "C", "templateId": tpl["id"], "listId": l["id"]})
	if camp["minDelayMs"] != 8000.0 || camp["maxDelayMs"] != 20000.0 {
		t.Fatalf("default delays %v", camp)
	}
	cid := itoa(int(camp["id"].(float64)))
	if code, camp, _ = full.do("POST", "/api/v1/campaigns/"+cid+"/start", nil); code != 200 || camp["status"] != "running" {
		t.Fatalf("start %d %v", code, camp)
	}
	step()
	if code, m = send("", map[string]any{"phone": "+919000000005", "templateId": tpl["id"], "name": "Chetan"}); code != 202 {
		t.Fatalf("template message %d %v", code, m)
	}
	step()
	step()
	want := []string{"919000000003@c.us|Hello Asha", "919000000005@c.us|Hello Chetan", "919000000004@c.us|Hello Bina"}
	if got := snd.texts[1:]; strings.Join(got, ";") != strings.Join(want, ";") {
		t.Fatalf("order %v", got)
	}
	if _, camp, _ = full.do("GET", "/api/v1/campaigns/"+cid, nil); camp["status"] != "completed" {
		t.Fatalf("campaign %v", camp)
	}
	if _, page, _ := owner.do("GET", "/api/messages?limit=2", nil); page["total"].(float64) != 7 || len(page["items"].([]any)) != 2 {
		t.Fatalf("messages page %v", page)
	}

	// usage
	_, u, _ := owner.do("GET", "/api/tokens/"+fullID+"/usage", nil)
	days := u["days"].([]any)
	today := days[len(days)-1].(map[string]any)
	if len(days) != 30 || today["requests"].(float64) < 10 || today["errors"].(float64) < 4 || u["token"].(map[string]any)["messages"].(float64) != 7 {
		t.Fatalf("usage %v", u)
	}
	routes, _ := json.Marshal(u["routes"])
	if !strings.Contains(string(routes), `"POST /messages/{id}/cancel"`) || !strings.Contains(string(routes), `"unknown endpoint"`) {
		t.Fatalf("routes %s", routes)
	}

	// members manage their own tokens; the owner manages all
	m1 := client{t: t, srv: srv, tok: "member", ws: ws}
	memberID, memberTok := create(m1, "full", nil)
	if _, _, list := m1.do("GET", "/api/tokens", nil); len(list) != 1 {
		t.Fatalf("a member sees %d tokens", len(list))
	}
	if _, _, list := owner.do("GET", "/api/tokens", nil); len(list) != 4 {
		t.Fatalf("the owner sees %d tokens", len(list))
	}
	if code, _, _ := m1.do("POST", "/api/tokens/"+fullID+"/revoke", nil); code != 404 {
		t.Fatalf("a member revoked the owner's token: %d", code)
	}
	if code, _, _ := (client{t: t, srv: srv, tok: "owner", ws: otherWS}).do("GET", "/api/tokens", nil); code != 403 {
		t.Fatalf("other workspace: %d", code)
	}

	// a token dies with its creator's membership, on expiry, on a plan change and on revoke
	pool.Exec(ctx, `DELETE FROM workspace_members WHERE user_id=$1`, member)
	if code, _, _ := memberTok.do("GET", "/api/v1/account", nil); code != 401 {
		t.Fatalf("token of a removed member: %d", code)
	}
	if code, out, _ := owner.do("POST", "/api/tokens/"+memberID+"/revoke", nil); code != 200 || out["status"] != "revoked" {
		t.Fatalf("owner revokes %d %v", code, out)
	}
	pool.Exec(ctx, `UPDATE api_tokens SET expires_at=now()-interval '1 second' WHERE access='read'`)
	if code, out, _ := read.do("GET", "/api/v1/lists", nil); code != 401 || !strings.Contains(out["error"].(string), "expired") {
		t.Fatalf("expired %d %v", code, out)
	}
	pool.Exec(ctx, `UPDATE plans SET features='{}'`)
	if code, _, _ := full.do("GET", "/api/v1/account", nil); code != 403 {
		t.Fatalf("plan without the web app: %d", code)
	}
	pool.Exec(ctx, `UPDATE plans SET features='{"web_app": true}'`)
	for range 2 { // the second time changes nothing
		if code, out, _ := owner.do("POST", "/api/tokens/"+fullID+"/revoke", nil); code != 200 || out["status"] != "revoked" {
			t.Fatalf("revoke %d %v", code, out)
		}
	}
	if code, out, _ := full.do("GET", "/api/v1/account", nil); code != 401 || !strings.Contains(out["error"].(string), "revoked") {
		t.Fatalf("revoked %d %v", code, out)
	}
	// misuse: the daily limit, and revoking stops what is still waiting
	pool.Exec(ctx, `UPDATE workspaces SET api_daily_limit=4 WHERE id=$1`, ws)
	thiefID, thief := create(owner, "full", nil)
	sender = thief
	if code, _ := send("a", map[string]any{"phones": []string{"+919000000021", "+919000000022"}, "body": "spam"}); code != 202 {
		t.Fatalf("under the limit: %d", code)
	}
	if code, out := send("b", map[string]any{"phones": []string{"+919000000023", "+919000000024", "+919000000025"}, "body": "spam"}); code != 429 {
		t.Fatalf("over the limit: %d %v", code, out)
	}
	campaign := func(c client) string {
		t.Helper()
		_, camp, _ := c.do("POST", "/api/v1/campaigns", map[string]any{"name": "S", "templateId": tpl["id"], "listId": l["id"]})
		return itoa(int(camp["id"].(float64)))
	}
	running, scheduled := campaign(thief), campaign(thief)
	if code, out, _ := thief.do("POST", "/api/v1/campaigns/"+running+"/start", nil); code != 200 { // two recipients: exactly at the limit
		t.Fatalf("campaign at the limit: %d %v", code, out)
	}
	if code, _, _ := thief.do("POST", "/api/v1/campaigns/"+scheduled+"/start", nil); code != 429 {
		t.Fatalf("campaign over the limit: %d", code)
	}
	if code, _ := send("c", map[string]any{"phone": "+919000000023", "body": "spam"}); code != 429 {
		t.Fatalf("single message over the limit: %d", code)
	}
	if code, _ := send("a", map[string]any{"phones": []string{"+919000000021", "+919000000022"}, "body": "spam"}); code != 200 {
		t.Fatalf("a repeat must not count again: %d", code)
	}
	if _, a, _ := thief.do("GET", "/api/v1/account", nil); a["token"].(map[string]any)["last24h"] != 4.0 || a["token"].(map[string]any)["dailyLimit"] != 4.0 {
		t.Fatalf("account %v", a["token"])
	}
	// a schedule that comes due over the limit is dropped with a reason
	due := func() map[string]any {
		t.Helper()
		if code, _, _ := thief.do("POST", "/api/v1/campaigns/"+scheduled+"/schedule", map[string]any{"scheduledAt": time.Now().Add(time.Hour).UnixMilli()}); code != 200 {
			t.Fatalf("schedule %d", code)
		}
		pool.Exec(ctx, `UPDATE cloud_campaigns SET scheduled_at=now()-interval '1 second' WHERE id=$1::bigint`, scheduled)
		if _, err := st.StartDue(ctx); err != nil {
			t.Fatal(err)
		}
		_, c, _ := thief.do("GET", "/api/v1/campaigns/"+scheduled, nil)
		return c
	}
	if c := due(); c["status"] != "draft" || c["scheduledAt"] != nil || !strings.Contains(c["scheduleError"].(string), "daily limit") {
		t.Fatalf("due over the limit %v", c)
	}
	thief.do("POST", "/api/v1/campaigns/"+scheduled+"/schedule", map[string]any{"scheduledAt": time.Now().Add(time.Hour).UnixMilli()})
	if _, out, _ := owner.do("POST", "/api/tokens/"+thiefID+"/revoke", nil); out["waiting"] != 0.0 || out["messages"] != 4.0 {
		t.Fatalf("revoke %v", out)
	}
	before := len(snd.texts)
	for range 3 {
		step()
	}
	if len(snd.texts) != before {
		t.Fatalf("sent after revoking: %v", snd.texts[before:])
	}
	if _, c, _ := owner.do("GET", "/api/campaigns/"+running, nil); c["status"] != "cancelled" || c["counts"].(map[string]any)["cancelled"] != 2.0 {
		t.Fatalf("campaign of a revoked token %v", c)
	}
	if _, c, _ := owner.do("GET", "/api/campaigns/"+scheduled, nil); c["scheduledAt"] != nil {
		t.Fatalf("schedule of a revoked token %v", c)
	}
	// starting from the web app is not limited by an API token
	if code, _, _ := owner.do("POST", "/api/campaigns/"+scheduled+"/start", nil); code != 200 {
		t.Fatalf("start in the web app: %d", code)
	}
	if code, _, _ := owner.do("POST", "/api/campaigns", map[string]any{"name": "Fast", "templateId": tpl["id"], "listId": l["id"], "minDelayMs": 0, "maxDelayMs": 0}); code != 400 {
		t.Fatalf("campaign without delays: %d", code)
	}
	// allowed addresses
	if code, _, _ := owner.do("POST", "/api/tokens", map[string]any{"name": "x", "access": "read", "allowedIps": []string{"my server"}}); code != 400 {
		t.Fatalf("bad address: %d", code)
	}
	ipID, ipTok := create(owner, "full", nil)
	from := func(xff string) int {
		req, _ := http.NewRequest("GET", srv.URL+"/api/v1/account", nil)
		req.Header.Set("X-Forwarded-For", xff)
		code, _, _ := ipTok.send(req)
		return code
	}
	if code, tk, _ := owner.do("POST", "/api/tokens/"+ipID+"/allowed-ips", map[string]any{"allowedIps": []string{"203.0.113.7", "198.51.100.9/24"}}); code != 200 || len(tk["allowedIps"].([]any)) != 2 {
		t.Fatalf("allowed addresses %d %v", code, tk)
	}
	for xff, want := range map[string]int{"203.0.113.7": 200, "198.51.100.200": 200, "203.0.113.8": 403,
		"203.0.113.7, 192.0.2.1": 403 /* the first entry is the caller's own claim */} {
		if code := from(xff); code != want {
			t.Fatalf("from %s: %d want %d", xff, code, want)
		}
	}
	if u, _ := st.APITokenUsage(ctx, ws, uid, atoi(ipID)); u.Token.DeniedAt == nil || u.Token.LastIP == "" {
		t.Fatalf("refused address not recorded: %+v", u.Token)
	}

	// the operator's overview flags the refused address
	var alerts []string
	if err := pool.QueryRow(ctx, `SELECT alerts FROM api_usage_overview() WHERE workspace_id=$1`, ws).Scan(&alerts); err != nil || !slices.Contains(alerts, "wrong_address") || slices.Contains(alerts, "spike") {
		t.Fatalf("overview %v %v", alerts, err)
	}
	// blocking the user in /admin
	_, blocked := create(owner, "full", nil)
	pool.Exec(ctx, `UPDATE auth.users SET banned_until=now()+interval '1 day' WHERE id=$1`, uid)
	if code, _, _ := blocked.do("GET", "/api/v1/account", nil); code != 401 {
		t.Fatalf("token of a blocked user: %d", code)
	}
	var audit int
	pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action='api_token.revoke'`).Scan(&audit)
	if audit != 3 {
		t.Fatalf("audit rows %d", audit)
	}
}

func atoi(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

func TestStopReplies(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	uid, ws := testdb.Seed(t, pool, 50)
	var config any
	wahaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/lids/777"):
			io.WriteString(w, `{"lid":"777@lid","pn":"919000000001@c.us"}`)
		case strings.Contains(r.URL.Path, "/lids/"):
			io.WriteString(w, `{"lid":"x","pn":null}`)
		case r.Method == "PUT":
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			config = b["config"]
			io.WriteString(w, `{}`)
		default:
			json.NewEncoder(w).Encode(map[string]any{"name": "s", "status": "WORKING", "config": config})
		}
	}))
	defer wahaSrv.Close()
	pool.Exec(ctx, `INSERT INTO workspace_waha(workspace_id,base_url,session) VALUES($1,$2,'default')`, ws, wahaSrv.URL)
	for _, p := range []string{"919000000001", "919000000002"} {
		pool.Exec(ctx, `INSERT INTO cloud_messages(workspace_id,phone_e164,chat_id,status,idempotency_key) VALUES($1,'+'||$2::text,$2::text||'@c.us','sent',$2::text)`, ws, p)
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	deps := &Deps{Store: &store.Store{DB: pool}, Auth: tokens{"owner": uid}, MediaSecret: bytes.Repeat([]byte{7}, 32), PublicURL: "https://app.example.com/", Log: quiet}
	srv := httptest.NewServer(Routes(deps))
	defer srv.Close()
	owner := client{t: t, srv: srv, tok: "owner", ws: ws}

	// turning it on keeps other settings and waits for a send in progress
	config = map[string]any{"proxy": nil, "debug": true, "webhooks": []any{map[string]any{"url": "https://other.example"}}}
	if _, o, _ := owner.do("GET", "/api/opt-outs", nil); o["automatic"] != "off" {
		t.Fatalf("before %v", o)
	}
	pool.Exec(ctx, `INSERT INTO cloud_workspace_state(workspace_id,lease_owner,lease_until) VALUES($1,'w',now()+interval '1 minute')`, ws)
	if code, _, _ := owner.do("POST", "/api/opt-outs/automatic", nil); code != 409 {
		t.Fatalf("while sending: %d", code)
	}
	pool.Exec(ctx, `UPDATE cloud_workspace_state SET lease_until=NULL`)
	if code, o, _ := owner.do("POST", "/api/opt-outs/automatic", nil); code != 200 || o["automatic"] != "on" {
		t.Fatalf("turn on %d %v", code, o)
	}
	hooks := config.(map[string]any)["webhooks"].([]any)
	if len(hooks) != 2 || config.(map[string]any)["debug"] != true || hooks[1].(map[string]any)["url"] != "https://app.example.com/api/hooks/waha/"+ws {
		t.Fatalf("config %v", config)
	}

	reply := func(key, from, text string) int {
		b, _ := json.Marshal(map[string]any{"event": "message", "payload": map[string]any{"from": from, "fromMe": false, "body": text}})
		m := hmac.New(sha512.New, []byte(key))
		m.Write(b)
		req, _ := http.NewRequest("POST", srv.URL+"/api/hooks/waha/"+ws, bytes.NewReader(b))
		req.Header.Set("X-Webhook-Hmac", hex.EncodeToString(m.Sum(nil)))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	blocked := func() int {
		var n int
		pool.QueryRow(ctx, `SELECT count(*) FROM cloud_suppressions WHERE workspace_id=$1`, ws).Scan(&n)
		return n
	}
	key := deps.hook(ws).Key
	if code := reply("wrong", "919000000002@c.us", "STOP"); code != 401 || blocked() != 0 {
		t.Fatalf("unsigned: %d", code)
	}
	for _, x := range [][2]string{{"919000000002@c.us", "stop by at 5"}, {"919999999999@c.us", "STOP"}, {"888@lid", "STOP"}, {"123@g.us", "STOP"}} {
		if code := reply(key, x[0], x[1]); code != 200 || blocked() != 0 {
			t.Fatalf("%v: %d, %d blocked", x, code, blocked())
		}
	}
	reply(key, "919000000002@c.us", "Stop.")
	reply(key, "777@lid", "STOP")
	if blocked() != 2 {
		t.Fatalf("blocked %d", blocked())
	}
	// the customer can't undo a STOP, not even by blocking the number first
	owner.do("POST", "/api/suppressions", map[string]any{"phone": "+919000000002", "reason": "mine"})
	if code, _, _ := owner.do("POST", "/api/opt-outs/remove", map[string]any{"phone": "+919000000002"}); code != 404 || blocked() != 2 {
		t.Fatalf("removed a STOP: %d", code)
	}
	reply(key, "919000000002@c.us", "START")
	if blocked() != 1 {
		t.Fatal("START")
	}
	owner.do("POST", "/api/suppressions", map[string]any{"phone": "+919000000003", "reason": "asked by phone"})
	if code, _, _ := owner.do("POST", "/api/opt-outs/remove", map[string]any{"phone": "+919000000003"}); code != 200 {
		t.Fatalf("remove own: %d", code)
	}
}
