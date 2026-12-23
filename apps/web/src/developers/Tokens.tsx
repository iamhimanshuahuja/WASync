import { useCallback, useEffect, useState, type FormEvent } from "react";
import { BarChart3, KeyRound, Loader2, Plus } from "lucide-react";
import { backend } from "@/lib/api";
import { navigate } from "@/lib/router";
import type { ApiMessagePage, ApiToken, ApiTokenUsage } from "@/lib/types";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input, Label } from "@/components/ui/input";
import { CopyButton } from "./kit";

const message = (e: unknown) => (e instanceof Error ? e.message : String(e));
const date = (ms: number) => new Date(ms).toLocaleDateString(undefined, { dateStyle: "medium" });
const time = (ms: number) => new Date(ms).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
const TONE = { active: "success", expired: "warning", revoked: "danger" } as const;
const MESSAGE_TONE: Record<string, "success" | "danger" | "warning"> = { sent: "success", failed: "danger", unknown: "warning" };
const DAY = 24 * 3600 * 1000;

export function Tokens({ secret, setSecret }: { secret: string; setSecret: (s: string) => void }) {
  const [tokens, setTokens] = useState<ApiToken[] | null>(null);
  const [messages, setMessages] = useState<ApiMessagePage | null>(null);
  const [creating, setCreating] = useState(false);
  const [openId, setOpenId] = useState(0);
  const [error, setError] = useState("");

  const load = useCallback(() => {
    backend.apiTokens!().then(setTokens).catch((e) => setError(message(e)));
    backend.apiMessages!(10).then(setMessages).catch((e) => setError(message(e)));
  }, []);
  useEffect(load, [load]);

  const revoke = async (t: ApiToken) => {
    if (!confirm(`Revoke "${t.name}"? Any software using it stops working immediately${t.waiting ? `, and ${t.waiting.toLocaleString()} waiting ${t.waiting === 1 ? "message is" : "messages are"} cancelled` : ""}. This can't be undone.`)) return;
    setError("");
    try {
      await backend.revokeApiToken!(t.id);
      if (secret.endsWith(t.hint.slice(-4))) setSecret("");
      load();
    } catch (e) {
      setError(message(e));
    }
  };

  return (
    <div className="flex flex-col gap-6">
      {secret && (
        <Card className="border-primary/50">
          <CardHeader>
            <CardTitle>Copy your new token now</CardTitle>
            <CardDescription>For safety it is shown only once. Keep it on your server, never in a web page or a mobile app.</CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            <div className="flex flex-wrap items-center gap-2">
              <code className="min-w-0 flex-1 break-all rounded-md border border-border bg-muted px-3 py-2 text-sm">{secret}</code>
              <CopyButton text={secret} label="Copy token" />
            </div>
            <div className="flex flex-wrap gap-2">
              <Button size="sm" onClick={() => navigate("/developers/guide")}>Next: send your first message</Button>
              <Button size="sm" variant="outline" onClick={() => navigate("/developers/docs")}>Try it in Swagger</Button>
              <Button size="sm" variant="ghost" onClick={() => setSecret("")}>I've saved it</Button>
            </div>
          </CardContent>
        </Card>
      )}

      {error && <p role="alert" className="rounded-md bg-destructive/10 p-3 text-sm text-destructive">{error}</p>}

      {creating && <CreateToken onCancel={() => setCreating(false)} onCreated={(s) => { setSecret(s); setCreating(false); load(); }} />}

      <Card>
        <CardHeader className="flex-row flex-wrap items-center justify-between gap-3">
          <div className="grid gap-1">
            <CardTitle>API tokens</CardTitle>
            <CardDescription>Use a separate token for each system, so you can revoke one without stopping the others.</CardDescription>
          </div>
          {!creating && !!tokens?.length && <Button size="sm" onClick={() => setCreating(true)}><Plus className="h-4 w-4" /> Create token</Button>}
        </CardHeader>
        <CardContent>
          {!tokens ? !error && <Loader2 className="h-5 w-5 animate-spin text-muted-foreground" />
            : !tokens.length ? (
              <div className="grid justify-items-center gap-3 py-8 text-center text-sm text-muted-foreground">
                <KeyRound className="h-8 w-8" />
                <p>No tokens yet. Create one to connect your software.</p>
                {!creating && <Button onClick={() => setCreating(true)}><Plus className="h-4 w-4" /> Create token</Button>}
              </div>
            ) : (
              <ul className="divide-y divide-border">
                {tokens.map((t) => (
                  <li key={t.id} className="py-4 first:pt-0 last:pb-0">
                    <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
                      <div className="min-w-0 flex-1 basis-64">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="font-medium">{t.name}</span>
                          <Badge tone={TONE[t.status]}>{t.status[0].toUpperCase() + t.status.slice(1)}</Badge>
                          <Badge>{t.access === "full" ? "Full access" : "Read only"}</Badge>
                        </div>
                        <p className="mt-1 text-xs text-muted-foreground">
                          <code>{t.hint}</code> · created {date(t.createdAt)}{t.createdBy && ` by ${t.createdBy}`}
                          {t.revokedAt ? ` · revoked ${time(t.revokedAt)}` : t.expiresAt ? ` · ${t.status === "expired" ? "expired" : "expires"} ${date(t.expiresAt)}` : " · no expiry"}
                        </p>
                      </div>
                      <div className="text-xs text-muted-foreground sm:text-right">
                        <div>{t.requests.toLocaleString()} {t.requests === 1 ? "request" : "requests"} · {t.messages.toLocaleString()} {t.messages === 1 ? "message" : "messages"}</div>
                        <div>{t.status === "active" && `${t.last24h.toLocaleString()} of ${t.dailyLimit.toLocaleString()} messages in 24 hours · `}{t.lastUsedAt ? `Last used ${time(t.lastUsedAt)}${t.lastIp ? ` from ${t.lastIp}` : ""}` : "Never used"}</div>
                      </div>
                      <div className="flex gap-2">
                        <Button size="sm" variant="outline" aria-expanded={openId === t.id} onClick={() => setOpenId(openId === t.id ? 0 : t.id)}><BarChart3 className="h-3.5 w-3.5" /> Usage</Button>
                        {t.canRevoke && <Button size="sm" variant="outline" className="text-destructive" onClick={() => revoke(t)}>Revoke</Button>}
                      </div>
                    </div>
                    {t.deniedAt && t.status === "active" && (
                      <p className="mt-3 rounded-md border border-warning/40 bg-warning/10 px-3 py-2 text-sm">
                        A request from {t.deniedIp} was refused on {time(t.deniedAt)}. If that wasn't your server, revoke this token and create a new one.
                      </p>
                    )}
                    {openId === t.id && <><Usage id={t.id} /><AllowedIps t={t} onSaved={load} /></>}
                  </li>
                ))}
              </ul>
            )}
        </CardContent>
      </Card>

      {!!messages?.total && (
        <Card>
          <CardHeader className="flex-row flex-wrap items-center justify-between gap-3">
            <div className="grid gap-1">
              <CardTitle>Messages sent through the API</CardTitle>
              <CardDescription>The latest {messages.items.length} of {messages.total.toLocaleString()} single messages. Campaigns are on the Campaigns page.</CardDescription>
            </div>
            <Button size="sm" variant="outline" onClick={load}>Refresh</Button>
          </CardHeader>
          <CardContent className="overflow-x-auto">
            <table className="w-full text-sm">
              <thead><tr className="text-left text-xs text-muted-foreground">{["To", "Message", "Status", "Queued"].map((h) => <th key={h} className="border-b border-border py-2 pr-4 font-medium">{h}</th>)}</tr></thead>
              <tbody>
                {messages.items.map((m) => (
                  <tr key={m.id}>
                    <td className="whitespace-nowrap border-b border-border py-2 pr-4">{m.phone}{m.name && <span className="text-muted-foreground"> {m.name}</span>}</td>
                    <td className="max-w-xs truncate border-b border-border py-2 pr-4" title={m.body}>{m.body || "Image"}</td>
                    <td className="border-b border-border py-2 pr-4"><Badge tone={MESSAGE_TONE[m.status] ?? "default"}>{m.status}</Badge>{m.error && <div className="mt-1 text-xs text-muted-foreground">{m.error}</div>}</td>
                    <td className="whitespace-nowrap border-b border-border py-2">{time(m.createdAt)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </CardContent>
        </Card>
      )}
    </div>
  );
}

function CreateToken({ onCancel, onCreated }: { onCancel: () => void; onCreated: (secret: string) => void }) {
  const [name, setName] = useState("");
  const [access, setAccess] = useState<ApiToken["access"]>("full");
  const [days, setDays] = useState(0);
  const [ips, setIps] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const r = await backend.createApiToken!({ name, access, expiresAt: days ? Date.now() + days * DAY : undefined, allowedIps: splitIps(ips) });
      onCreated(r.secret);
    } catch (err) {
      setError(message(err));
      setBusy(false);
    }
  };
  const select = "h-9 w-full rounded-md border border-border bg-card px-2 text-sm outline-none focus:ring-2 focus:ring-primary/40";
  return (
    <Card>
      <CardHeader><CardTitle>Create a token</CardTitle></CardHeader>
      <CardContent>
        <form className="grid gap-4 sm:grid-cols-3" onSubmit={submit}>
          <div className="grid content-start gap-1.5">
            <Label htmlFor="tk-name">Name</Label>
            <Input id="tk-name" autoFocus required maxLength={80} placeholder="e.g. My website" value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <div className="grid content-start gap-1.5">
            <Label htmlFor="tk-access">Access</Label>
            <select id="tk-access" className={select} value={access} onChange={(e) => setAccess(e.target.value as ApiToken["access"])}>
              <option value="full">Full: send messages, run campaigns</option>
              <option value="read">Read only: see results</option>
            </select>
          </div>
          <div className="grid content-start gap-1.5">
            <Label htmlFor="tk-exp">Expires</Label>
            <select id="tk-exp" className={select} value={days} onChange={(e) => setDays(Number(e.target.value))}>
              <option value={0}>Never, until revoked</option>
              <option value={30}>In 30 days</option>
              <option value={90}>In 90 days</option>
              <option value={365}>In 1 year</option>
            </select>
          </div>
          <div className="grid gap-1.5 sm:col-span-3">
            <Label htmlFor="tk-ips">Allowed server addresses (recommended)</Label>
            <Input id="tk-ips" placeholder="e.g. 203.0.113.7" value={ips} onChange={(e) => setIps(e.target.value)} />
            <p className="text-xs text-muted-foreground">Your server's public IP address; separate several with commas. A stolen token then doesn't work anywhere else. Empty means it works from any computer.</p>
          </div>
          {error && <p role="alert" className="text-sm text-destructive sm:col-span-3">{error}</p>}
          <div className="flex gap-2 sm:col-span-3">
            <Button type="submit" disabled={busy}>{busy && <Loader2 className="h-4 w-4 animate-spin" />} Create token</Button>
            <Button type="button" variant="ghost" onClick={onCancel}>Cancel</Button>
          </div>
        </form>
      </CardContent>
    </Card>
  );
}

const splitIps = (s: string) => s.split(/[\s,;]+/).filter(Boolean);

function AllowedIps({ t, onSaved }: { t: ApiToken; onSaved: () => void }) {
  const [ips, setIps] = useState(t.allowedIps.join(", "));
  const [msg, setMsg] = useState("");
  const [error, setError] = useState("");
  if (t.status !== "active") return null;
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setMsg("");
    setError("");
    try {
      const n = await backend.setApiTokenIps!(t.id, splitIps(ips));
      setIps(n.allowedIps.join(", "));
      setMsg(n.allowedIps.length ? "Saved. Other addresses are refused." : "Saved. The token works from any address.");
      onSaved();
    } catch (err) {
      setError(message(err));
    }
  };
  return (
    <form className="mt-4 grid gap-1.5" onSubmit={submit}>
      <Label htmlFor={`ips-${t.id}`}>Allowed server addresses</Label>
      <div className="flex gap-2">
        <Input id={`ips-${t.id}`} className="max-w-md" placeholder="Any address" value={ips} onChange={(e) => setIps(e.target.value)} />
        <Button type="submit" variant="outline">Save</Button>
      </div>
      {error ? <p role="alert" className="text-sm text-destructive">{error}</p>
        : <p className="text-xs text-muted-foreground" aria-live="polite">{msg || "IP addresses or ranges, separated by commas. Swagger's \"Try it out\" uses your own computer's address."}</p>}
    </form>
  );
}

function Usage({ id }: { id: number }) {
  const [u, setU] = useState<ApiTokenUsage | null>(null);
  const [error, setError] = useState("");
  const [hover, setHover] = useState(-1);
  useEffect(() => { backend.apiTokenUsage!(id).then(setU).catch((e) => setError(message(e))); }, [id]);
  if (error) return <p role="alert" className="mt-3 text-sm text-destructive">{error}</p>;
  if (!u) return <Loader2 className="mt-3 h-5 w-5 animate-spin text-muted-foreground" />;
  const total = u.days.reduce((n, d) => n + d.requests, 0);
  const errors = u.days.reduce((n, d) => n + d.errors, 0);
  const top = Math.max(...u.days.map((d) => d.requests));
  // Days are UTC dates; format them without shifting to the local zone.
  const day = (s: string) => new Date(s + "T00:00:00Z").toLocaleDateString(undefined, { day: "numeric", month: "short", timeZone: "UTC" });
  const h = u.days[hover];
  if (!total) return <p className="mt-3 text-sm text-muted-foreground">No requests in the last 30 days.</p>;
  return (
    <div className="mt-4 grid gap-6 rounded-lg bg-muted/50 p-4 md:grid-cols-2">
      <div>
        <div className="flex justify-between gap-3 text-sm">
          <span className="font-medium">Requests per day, last 30 days</span>
          <span className="text-muted-foreground" aria-live="polite">
            {h ? `${day(h.day)}: ${h.requests.toLocaleString()}${h.errors ? `, ${h.errors} failed` : ""}` : `${total.toLocaleString()} total${errors ? `, ${errors.toLocaleString()} failed` : ""}`}
          </span>
        </div>
        <div className="mt-3 text-xs text-muted-foreground">{top.toLocaleString()}</div>
        <div className="flex h-24 border-b border-t border-border" role="img" onMouseLeave={() => setHover(-1)}
          aria-label={`${total} requests in 30 days, at most ${top} in a day`}>
          {u.days.map((d, i) => (
            <div key={d.day} className="flex h-full flex-1 items-end px-px" onMouseEnter={() => setHover(i)} onClick={() => setHover(i)}>
              {d.requests > 0 && <div className={i === hover ? "w-full rounded-t bg-foreground" : "w-full rounded-t bg-primary"} style={{ height: `max(2px, ${(d.requests / top) * 100}%)` }} />}
            </div>
          ))}
        </div>
        <div className="mt-1 flex justify-between text-xs text-muted-foreground"><span>{day(u.days[0].day)}</span><span>{day(u.days[u.days.length - 1].day)}</span></div>
      </div>
      <table className="w-full self-start text-sm">
        <thead><tr className="text-left text-xs text-muted-foreground"><th className="pb-2 font-medium">Endpoint</th><th className="pb-2 text-right font-medium">Requests</th><th className="pb-2 pl-3 text-right font-medium">Failed</th></tr></thead>
        <tbody>
          {u.routes.map((r) => (
            <tr key={r.route}>
              <td className="border-t border-border py-1.5"><code className="break-all text-xs">{r.route}</code></td>
              <td className="border-t border-border py-1.5 text-right tabular-nums">{r.requests.toLocaleString()}</td>
              <td className="border-t border-border py-1.5 pl-3 text-right tabular-nums">{r.errors.toLocaleString()}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
