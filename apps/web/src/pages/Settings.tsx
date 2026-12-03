import { useEffect, useState } from "react";
import { Copy, ExternalLink } from "lucide-react";
import { backend, ApiError } from "@/lib/api";
import type { AppStatus, SettingsView, LocalSettings } from "@/lib/types";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input, Label } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { formatUptime } from "@/lib/utils";
import { stateLabel } from "@/lib/status";
import { LicenseCard } from "@/pages/License";

export function SettingsPage() {
  const [s, setS] = useState<SettingsView | null>(null);
  const [status, setStatus] = useState<AppStatus | null>(null);
  const [port, setPort] = useState("");
  const [wahaKey, setWahaKey] = useState("");
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);

  useEffect(() => {
    backend.settings?.().then((v) => { setS(v); setPort(String(v.preferredPort)); });
    const load = () => backend.status().then(setStatus).catch(() => {});
    load();
    const t = setInterval(load, 10000);
    return () => clearInterval(t);
  }, []);

  if (backend.target !== "local") return <p>Server settings only apply to the desktop app.</p>;
  if (!s) return <p>Loading…</p>;

  const save = async (patch: Partial<LocalSettings>) => {
    try {
      const next = await backend.saveSettings!({ ...s, ...patch });
      setS(next);
      setMsg({ ok: true, text: "Saved." });
    } catch (e) {
      setMsg({ ok: false, text: (e as Error).message });
    }
  };

  const applyPort = async () => {
    const p = Number(port);
    if (!Number.isInteger(p) || p < 1024 || p > 65535) {
      setMsg({ ok: false, text: "Choose a port between 1024 and 65535." });
      return;
    }
    try {
      const r = await backend.changePort!(p);
      setMsg({ ok: true, text: `Now listening on ${r.url}. Moving you there…` });
      // Same cookie works on the new port; campaigns keep running throughout.
      setTimeout(() => location.assign(r.url + "/settings"), 400);
    } catch (e) {
      setMsg({ ok: false, text: e instanceof ApiError ? e.message : String(e) });
    }
  };

  const toggles: { key: keyof LocalSettings; label: string; hint?: string }[] = [
    { key: "autoSelectPort", label: "Automatically select another port if occupied" },
    { key: "openBrowserOnLaunch", label: "Open default browser on application launch" },
    { key: "backgroundProcessing", label: "Keep processing when browser is closed", hint: "Takes effect at next start." },
    { key: "startOnLogin", label: "Start application automatically on system login" },
    { key: "desktopNotifications", label: "Enable desktop notifications" },
  ];

  return (
    <div className="flex flex-col gap-6">
      <h1 className="text-2xl font-semibold">Local Server Settings</h1>

      <LicenseCard />

      <Card>
        <CardHeader><CardTitle>Server address</CardTitle><CardDescription>Access is restricted to this computer.</CardDescription></CardHeader>
        <CardContent className="grid gap-4">
          <div className="flex flex-wrap items-center gap-2">
            <code className="rounded bg-muted px-2 py-1 text-sm">{s.activeUrl}</code>
            <Button size="sm" variant="outline" onClick={() => navigator.clipboard.writeText(s.activeUrl)}><Copy className="h-3 w-3" /> Copy URL</Button>
            <Button size="sm" variant="outline" onClick={() => window.open(s.activeUrl, "_blank")}><ExternalLink className="h-3 w-3" /> Open</Button>
            {s.portFellBack && <Badge tone="warning">Preferred port {s.preferredPort} was busy</Badge>}
          </div>
          <div className="grid gap-1.5 sm:max-w-xs">
            <Label htmlFor="port">Preferred server port</Label>
            <div className="flex gap-2">
              <Input id="port" inputMode="numeric" value={port} onChange={(e) => setPort(e.target.value)} />
              <Button onClick={applyPort}>Apply</Button>
            </div>
            <p className="text-xs text-muted-foreground">Application URL: http://127.0.0.1:{port || "…"}. Changing it does not interrupt campaigns.</p>
          </div>
          {toggles.map((t) => (
            <div key={t.key} className="flex items-center justify-between gap-4">
              <Label htmlFor={t.key} className="font-normal">{t.label}{t.hint && <span className="block text-xs text-muted-foreground">{t.hint}</span>}</Label>
              <Switch id={t.key} checked={Boolean(s[t.key])} onCheckedChange={(v) => save({ [t.key]: v })} />
            </div>
          ))}
          {msg && <p className={msg.ok ? "text-sm text-primary" : "text-sm text-destructive"}>{msg.text}</p>}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">WAHA connection {s.wahaManaged && <Badge tone="success">managed by your administrator</Badge>}</CardTitle>
          <CardDescription>{s.wahaManaged ? "These settings come with your license and can only be changed by your WASync administrator." : "The API key is stored in your operating system's credential store, never in the browser."}</CardDescription>
        </CardHeader>
        <CardContent className="grid gap-3 sm:max-w-md">
          <fieldset disabled={s.wahaManaged} className="grid gap-3 disabled:opacity-70">
          <div className="grid gap-1.5"><Label>WAHA URL</Label><Input key={s.wahaBaseUrl} defaultValue={s.wahaBaseUrl} onBlur={(e) => e.target.value !== s.wahaBaseUrl && save({ wahaBaseUrl: e.target.value })} /></div>
          <div className="grid gap-1.5"><Label>Session</Label><Input key={s.wahaSession} defaultValue={s.wahaSession} onBlur={(e) => e.target.value !== s.wahaSession && save({ wahaSession: e.target.value })} /></div>
          <div className="grid gap-1.5">
            <Label>API key {s.wahaApiKeyConfigured && <Badge tone="success">configured</Badge>}</Label>
            <div className="flex gap-2">
              <Input type="password" autoComplete="off" value={wahaKey} onChange={(e) => setWahaKey(e.target.value)} placeholder={s.wahaApiKeyConfigured ? "••••••••" : ""} />
              <Button variant="outline" onClick={async () => { await backend.setWahaKey!(wahaKey); setWahaKey(""); setS({ ...s, wahaApiKeyConfigured: wahaKey !== "" }); }}>Save</Button>
            </div>
          </div>
          </fieldset>
        </CardContent>
      </Card>

      <Card>
        <CardHeader><CardTitle>Status</CardTitle></CardHeader>
        <CardContent className="grid gap-1 text-sm">
          <Info k="Server status" v={status?.server.status} />
          <Info k="Active address" v={s.activeHost} />
          <Info k="Active port" v={status?.server.activePort} />
          <Info k="Preferred port" v={status?.server.preferredPort} />
          <Info k="Uptime" v={status ? formatUptime(status.server.uptimeSeconds) : undefined} />
          <Info k="Background worker" v={status ? stateLabel[status.worker.state] : undefined} />
          <Info k="Application version" v={status?.version} />
          <Info k="Edition" v={status?.edition} />
          <Info k="Data folder" v={s.dataDir} />
          <Info k="Database" v={s.databasePath} />
          <Info k="Message history kept for" v={`${s.retentionDays} days`} />
        </CardContent>
      </Card>

      <Card>
        <CardHeader><CardTitle>Example configuration</CardTitle></CardHeader>
        <CardContent>
          <pre className="overflow-x-auto rounded bg-muted p-3 text-xs">{JSON.stringify({ host: s.host, preferredPort: s.preferredPort, autoSelectPort: s.autoSelectPort, openBrowserOnLaunch: s.openBrowserOnLaunch, backgroundProcessing: s.backgroundProcessing, startOnLogin: s.startOnLogin, desktopNotifications: s.desktopNotifications }, null, 2)}</pre>
        </CardContent>
      </Card>
    </div>
  );
}

const Info = ({ k, v }: { k: string; v: unknown }) => (
  <div className="flex justify-between gap-4 border-b border-border py-1"><span className="text-muted-foreground">{k}</span><span className="truncate text-right">{v === undefined ? "–" : String(v)}</span></div>
);
