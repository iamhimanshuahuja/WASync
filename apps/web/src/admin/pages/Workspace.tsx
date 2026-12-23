import { useEffect, useState } from "react";
import { ArrowLeft, Copy, KeyRound, Plus, RefreshCw, Plug, Mail } from "lucide-react";
import { emailShare, inviteText, latestByPlatform, listVersions, type AppVersion } from "@/admin/share";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@wasync/ui/card";
import { Input, Label } from "@wasync/ui/input";
import { Button } from "@wasync/ui/button";
import { Badge } from "@wasync/ui/badge";
import { call, type License, type Plan, type Workspace } from "@/admin/api";
import { navigate } from "@/lib/router";
import { addMonths, fmtDate, fmtDateTime, fmtNum, fromDateInput, toDateInput } from "@/admin/format";
import { ErrorText, Notice, Select, Table, Td, Th, useAction, useLoad } from "@/admin/kit";

export const licenseTone = (status: string, expiresAt: string): "danger" | "success" | "warning" | "default" =>
  status === "active" ? (new Date(expiresAt) < new Date() ? "danger" : "success") : status === "suspended" ? "warning" : "default";

export function WorkspacePage({ id }: { id: string }) {
  const { data: ws, error, reload } = useLoad(() => call<Workspace>("get_workspace", { workspaceId: id }), [id]);
  const plans = useLoad(() => call<Plan[]>("list_plans"));
  const act = useAction(reload);

  if (error) return <ErrorText error={error} />;
  if (!ws) return <p className="text-muted-foreground">Loading…</p>;

  const rename = () => {
    const name = prompt("Workspace name", ws.name);
    if (name && name !== ws.name) act.run(() => call("rename_workspace", { workspaceId: id, name }), "Renamed.");
  };
  const remove = async () => {
    if (prompt(`This deletes the workspace, its licenses, devices and usage. Type the workspace name to confirm:`) !== ws.name) return;
    if (await act.run(() => call("delete_workspace", { workspaceId: id }))) navigate("/admin/workspaces");
  };
  const active = ws.licenses.find((l) => l.status === "active");

  return (
    <div className="flex flex-col gap-6">
      <div>
        <Button variant="ghost" size="sm" onClick={() => navigate("/admin/workspaces")}><ArrowLeft className="h-4 w-4" /> Workspaces</Button>
        <div className="mt-2 flex flex-wrap items-end justify-between gap-3">
          <div>
            <h1 className="text-2xl font-semibold">{ws.name}</h1>
            <p className="mt-1 text-sm text-muted-foreground">Owner {ws.ownerEmail ?? "–"} · created {fmtDate(ws.createdAt)} · <code className="text-xs">{ws.id}</code></p>
          </div>
          <div className="flex gap-2">
            <Button variant="outline" size="sm" onClick={rename}>Rename</Button>
            <Button variant="outline" size="sm" className="text-destructive" onClick={remove}>Delete</Button>
          </div>
        </div>
      </div>
      <Notice msg={act.msg} />

      <LicensesCard ws={ws} plans={plans.data ?? []} reload={reload} />
      <DevicesCard ws={ws} hasLicense={!!active} reload={reload} />
      <WahaCard ws={ws} reload={reload} />
      <MembersCard ws={ws} reload={reload} />
      <ApiCard ws={ws} reload={reload} />
      <UsageCard ws={ws} />
    </div>
  );
}

// ---- licenses ----

function LicensesCard({ ws, plans, reload }: { ws: Workspace; plans: Plan[]; reload: () => void }) {
  const { msg, busy, run } = useAction(reload);
  const [showNew, setShowNew] = useState(ws.licenses.length === 0);
  const [editing, setEditing] = useState<string | null>(null);

  return (
    <Card>
      <CardHeader className="flex-row items-start justify-between">
        <div>
          <CardTitle>Licenses</CardTitle>
          <CardDescription className="mt-1">One license is active at a time. Assigning a new one cancels the current one. Quota counts from the period start.</CardDescription>
        </div>
        <Button size="sm" onClick={() => setShowNew((v) => !v)}><Plus className="h-4 w-4" /> Assign license</Button>
      </CardHeader>
      <CardContent className="grid gap-4">
        {showNew && (
          <LicenseForm plans={plans} busy={busy} submitLabel="Assign"
            onCancel={() => setShowNew(false)}
            onSubmit={async (v) => { if (await run(() => call("create_license", { workspaceId: ws.id, ...v }), "License assigned.")) setShowNew(false); }} />
        )}
        <Notice msg={msg} />
        <Table>
          <thead><tr><Th>Plan</Th><Th>Status</Th><Th>Used / quota</Th><Th>Period</Th><Th>Expires</Th><Th className="text-right">Actions</Th></tr></thead>
          <tbody>
            {ws.licenses.map((l) => editing === l.id ? (
              <tr key={l.id}><Td colSpan={6}>
                <LicenseForm plans={plans} busy={busy} initial={l} submitLabel="Save"
                  onCancel={() => setEditing(null)}
                  onSubmit={async (v) => { if (await run(() => call("update_license", { licenseId: l.id, ...v }), "License updated.")) setEditing(null); }} />
              </Td></tr>
            ) : (
              <tr key={l.id}>
                <Td className="font-medium">{l.planName} <span className="text-xs font-normal text-muted-foreground">· {l.webApp ? "Desktop + Web app" : "Desktop only"}</span>{l.notes && <span className="block text-xs font-normal text-muted-foreground">{l.notes}</span>}</Td>
                <Td><Badge tone={licenseTone(l.status, l.expiresAt)}>{l.status === "active" && new Date(l.expiresAt) < new Date() ? "expired" : l.status}</Badge></Td>
                <Td className="tabular-nums">
                  {fmtNum(l.used)} / {fmtNum(l.quotaOverride ?? l.planQuota)}
                  {l.quotaOverride !== null && <span className="ml-1 text-xs text-muted-foreground">(override)</span>}
                  <QuotaBar used={l.used} quota={l.quotaOverride ?? l.planQuota} />
                </Td>
                <Td className="whitespace-nowrap">{fmtDate(l.periodStart)} – {fmtDate(l.periodEnd)}</Td>
                <Td className="whitespace-nowrap">{fmtDate(l.expiresAt)}</Td>
                <Td>
                  <div className="flex justify-end gap-1">
                    <Button size="sm" variant="ghost" onClick={() => setEditing(l.id)}>Edit</Button>
                    <Button size="sm" variant="ghost" title="Start a new 1-month quota period today"
                      onClick={() => confirm("Start a new one-month period today? Usage resets to 0 and the license is reactivated.") && run(() => call("renew_license", { licenseId: l.id, months: 1 }), "Renewed for one month.")}>
                      <RefreshCw className="h-3 w-3" /> Renew
                    </Button>
                    {l.status === "active" && <Button size="sm" variant="ghost" onClick={() => run(() => call("update_license", { licenseId: l.id, status: "suspended" }), "Suspended.")}>Suspend</Button>}
                    {l.status !== "active" && <Button size="sm" variant="ghost" onClick={() => run(() => call("update_license", { licenseId: l.id, status: "active" }), "Activated.")}>Activate</Button>}
                  </div>
                </Td>
              </tr>
            ))}
            {ws.licenses.length === 0 && <tr><Td colSpan={6} className="text-center text-muted-foreground">No license. The desktop app can't send until one is assigned.</Td></tr>}
          </tbody>
        </Table>
      </CardContent>
    </Card>
  );
}

const QuotaBar = ({ used, quota }: { used: number; quota: number }) => {
  const pct = quota > 0 ? Math.min(100, (used / quota) * 100) : 100;
  return (
    <div className="mt-1 h-1.5 w-28 overflow-hidden rounded-full bg-muted">
      <div className={pct >= 100 ? "h-full bg-destructive" : pct >= 80 ? "h-full bg-warning" : "h-full bg-primary"} style={{ width: `${pct}%` }} />
    </div>
  );
};

type LicenseInput = { planId: string; status?: string; periodStart: string; periodEnd: string; expiresAt: string; quotaOverride: number | null; notes: string };

function LicenseForm({ plans, initial, busy, submitLabel, onSubmit, onCancel }: {
  plans: Plan[]; initial?: License; busy: boolean; submitLabel: string;
  onSubmit: (v: LicenseInput) => void; onCancel: () => void;
}) {
  const now = new Date();
  const [chosenPlan, setPlanId] = useState(initial?.planId ?? "");
  const planId = chosenPlan || plans[0]?.id || ""; // plans may load after the form opens
  const [status, setStatus] = useState<string>(initial?.status ?? "active");
  const [periodStart, setPeriodStart] = useState(toDateInput(initial?.periodStart ?? now.toISOString()));
  const [periodEnd, setPeriodEnd] = useState(toDateInput(initial?.periodEnd ?? addMonths(now, 1).toISOString()));
  const [expiresAt, setExpiresAt] = useState(toDateInput(initial?.expiresAt ?? addMonths(now, 12).toISOString()));
  const [override, setOverride] = useState(initial?.quotaOverride == null ? "" : String(initial.quotaOverride));
  const [notes, setNotes] = useState(initial?.notes ?? "");
  const plan = plans.find((p) => p.id === planId);

  return (
    <form className="grid gap-3 rounded-lg border border-border p-4 sm:grid-cols-3"
      onSubmit={(e) => {
        e.preventDefault();
        onSubmit({
          planId, ...(initial ? { status } : {}),
          periodStart: fromDateInput(periodStart), periodEnd: fromDateInput(periodEnd), expiresAt: fromDateInput(expiresAt),
          quotaOverride: override === "" ? null : Number(override), notes,
        });
      }}>
      <Label className="grid gap-1.5"><span>Plan</span>
        <Select value={planId} onChange={(e) => setPlanId(e.target.value)} required>
          {plans.map((p) => <option key={p.id} value={p.id}>{p.name} · {fmtNum(p.monthly_quota)} msgs · {p.max_devices} devices · {p.features?.web_app ? "Desktop + Web app" : "Desktop only"}</option>)}
        </Select>
      </Label>
      {initial && (
        <Label className="grid gap-1.5"><span>Status</span>
          <Select value={status} onChange={(e) => setStatus(e.target.value)}>
            <option value="active">active</option><option value="suspended">suspended</option><option value="cancelled">cancelled</option>
          </Select>
        </Label>
      )}
      <Label className="grid gap-1.5"><span>Quota override</span>
        <Input type="number" min={0} value={override} onChange={(e) => setOverride(e.target.value)} placeholder={plan ? `plan: ${fmtNum(plan.monthly_quota)}` : ""} />
      </Label>
      <Label className="grid gap-1.5"><span>Period start</span><Input type="date" value={periodStart} onChange={(e) => setPeriodStart(e.target.value)} required /></Label>
      <Label className="grid gap-1.5"><span>Period end</span><Input type="date" value={periodEnd} onChange={(e) => setPeriodEnd(e.target.value)} required /></Label>
      <Label className="grid gap-1.5"><span>Expires</span><Input type="date" value={expiresAt} onChange={(e) => setExpiresAt(e.target.value)} required /></Label>
      <Label className="grid gap-1.5 sm:col-span-2"><span>Notes</span><Input value={notes} onChange={(e) => setNotes(e.target.value)} placeholder="Invoice #, deal terms…" /></Label>
      <div className="flex items-end gap-2">
        <Button type="submit" disabled={busy}>{submitLabel}</Button>
        <Button type="button" variant="outline" onClick={onCancel}>Cancel</Button>
      </div>
    </form>
  );
}

// ---- devices ----

function DevicesCard({ ws, hasLicense, reload }: { ws: Workspace; hasLicense: boolean; reload: () => void }) {
  const { msg, busy, run } = useAction(reload);
  const [code, setCode] = useState<{ code: string; expiresAt: string } | null>(null);
  const [hours, setHours] = useState("168");
  const [builds, setBuilds] = useState<AppVersion[]>([]);
  useEffect(() => { listVersions().then((v) => setBuilds(Object.values(latestByPlatform(v)) as AppVersion[])).catch(() => {}); }, []);

  const issue = () => run(async () => {
    setCode(await call<{ code: string; expiresAt: string }>("create_activation_code", { workspaceId: ws.id, validHours: Number(hours) }));
  });
  const openCodes = ws.activationCodes.filter((c) => !c.usedAt && new Date(c.expiresAt) > new Date());

  return (
    <Card>
      <CardHeader>
        <CardTitle>Devices</CardTitle>
        <CardDescription>Desktop apps activated for this workspace. Revoking stops sending on that device immediately.</CardDescription>
      </CardHeader>
      <CardContent className="grid gap-4">
        <div className="flex flex-wrap items-end gap-2 rounded-lg border border-border p-4">
          <div className="grid gap-1.5">
            <Label htmlFor="code-hours">Key can be used within</Label>
            <Select id="code-hours" className="w-36" value={hours} onChange={(e) => setHours(e.target.value)}>
              <option value="24">1 day</option><option value="168">7 days</option><option value="720">30 days</option>
            </Select>
          </div>
          <Button onClick={issue} disabled={busy}><KeyRound className="h-4 w-4" /> Generate license key</Button>
          {!hasLicense && <span className="text-sm text-warning">Assign an active license first, or activation will fail.</span>}
          {code && (
            <div className="basis-full rounded-md bg-primary/10 p-3">
              <p className="text-sm">Give this license key to the customer. WASync asks for it on first start. It activates one computer, is shown only now, and must be used before {fmtDateTime(code.expiresAt)}.</p>
              <div className="mt-2 flex items-center gap-2">
                <code className="break-all rounded bg-card px-3 py-1.5 font-mono text-base font-semibold tracking-wide">{code.code}</code>
                <Button size="sm" variant="outline" onClick={() => navigator.clipboard.writeText(code.code)}><Copy className="h-3 w-3" /> Copy</Button>
              </div>
              <div className="mt-3 grid gap-1.5">
                <span className="text-sm font-medium">Message with download link and key</span>
                <pre className="whitespace-pre-wrap rounded bg-card p-2 font-mono text-xs">{inviteText({ links: builds, key: code.code, workspace: ws.name, expiresAt: code.expiresAt })}</pre>
                <div className="flex flex-wrap gap-2">
                  <Button size="sm" variant="outline" onClick={() => navigator.clipboard.writeText(inviteText({ links: builds, key: code.code, workspace: ws.name, expiresAt: code.expiresAt }))}><Copy className="h-3 w-3" /> Copy message</Button>
                  <a href={emailShare("Your WASync download and license key", inviteText({ links: builds, key: code.code, workspace: ws.name, expiresAt: code.expiresAt }))}><Button size="sm" variant="outline"><Mail className="h-3 w-3" /> Email</Button></a>
                </div>
                {!builds.length && <p className="text-xs text-muted-foreground">Publish a build on the Downloads page to include the download link.</p>}
              </div>
            </div>
          )}
        </div>
        <Notice msg={msg} />
        <Table>
          <thead><tr><Th>Name</Th><Th>Platform</Th><Th>App version</Th><Th>Activated</Th><Th>Last seen</Th><Th>Status</Th><Th /></tr></thead>
          <tbody>
            {ws.devices.map((d) => (
              <tr key={d.id}>
                <Td className="font-medium">{d.name}</Td>
                <Td>{d.platform}</Td>
                <Td>{d.appVersion ?? "–"}</Td>
                <Td>{fmtDateTime(d.activatedAt)}</Td>
                <Td>{fmtDateTime(d.lastSeenAt)}</Td>
                <Td>{d.revokedAt ? <Badge tone="danger">revoked</Badge> : <Badge tone="success">active</Badge>}</Td>
                <Td className="text-right">
                  {!d.revokedAt && (
                    <div className="flex justify-end gap-1">
                      <Button size="sm" variant="ghost" onClick={() => { const n = prompt("Device name", d.name); if (n) run(() => call("rename_device", { deviceId: d.id, name: n }), "Renamed."); }}>Rename</Button>
                      <Button size="sm" variant="ghost" className="text-destructive" onClick={() => confirm(`Revoke ${d.name}? It stops sending right away.`) && run(() => call("revoke_device", { deviceId: d.id }), "Device revoked.")}>Revoke</Button>
                    </div>
                  )}
                </Td>
              </tr>
            ))}
            {ws.devices.length === 0 && <tr><Td colSpan={7} className="text-center text-muted-foreground">No devices yet. Generate a license key and enter it in the desktop app.</Td></tr>}
          </tbody>
        </Table>
        {openCodes.length > 0 && (
          <div className="text-sm">
            <p className="mb-1 font-medium">Unused license keys</p>
            {openCodes.map((c) => (
              <div key={c.id} className="flex items-center gap-3 border-b border-border py-1">
                <span className="text-muted-foreground">Issued {fmtDateTime(c.createdAt)}, expires {fmtDateTime(c.expiresAt)}</span>
                <Button size="sm" variant="ghost" onClick={() => run(() => call("revoke_code", { codeId: c.id }), "Key revoked.")}>Revoke</Button>
              </div>
            ))}
          </div>
        )}
      </CardContent>
    </Card>
  );
}

// ---- WAHA ----

function WahaCard({ ws, reload }: { ws: Workspace; reload: () => void }) {
  const { msg, busy, run } = useAction(reload);
  const [baseUrl, setBaseUrl] = useState(ws.waha?.baseUrl ?? "");
  const [session, setSession] = useState(ws.waha?.session ?? "");
  const [apiKey, setApiKey] = useState("");

  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    if (await run(() => call("set_waha", { workspaceId: ws.id, baseUrl, session, ...(apiKey ? { apiKey } : {}) }), "WAHA connection saved. Devices pick it up within a few minutes, or right away when WASync is opened.")) setApiKey("");
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2"><Plug className="h-4 w-4" /> WAHA connection {ws.waha ? <Badge tone="success">managed</Badge> : <Badge>not set</Badge>}</CardTitle>
        <CardDescription>Sent to every activated device of this workspace. Customers can't change it in the app while it is set here.</CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3">
        <form className="grid items-end gap-3 sm:grid-cols-[2fr_1fr_2fr_auto]" onSubmit={save}>
          <Label className="grid gap-1.5"><span>WAHA URL</span><Input value={baseUrl} onChange={(e) => setBaseUrl(e.target.value)} placeholder="https://waha.example.com" required /></Label>
          <Label className="grid gap-1.5"><span>Session (optional)</span><Input value={session === "default" ? "" : session} onChange={(e) => setSession(e.target.value)} placeholder="automatic: named after the workspace" />
            <span className="text-xs font-normal text-muted-foreground">Leave empty: the customer links their own number by scanning a QR code on the WhatsApp page of the app.</span></Label>
          <Label className="grid gap-1.5">
            <span>API key {ws.waha?.apiKeyConfigured && <Badge tone="success">configured</Badge>}</span>
            <Input type="password" autoComplete="off" value={apiKey} onChange={(e) => setApiKey(e.target.value)} placeholder={ws.waha?.apiKeyConfigured ? "•••••••• (leave empty to keep)" : "X-Api-Key"} />
          </Label>
          <Button type="submit" disabled={busy}>Save</Button>
        </form>
        <div className="flex flex-wrap items-center gap-3 text-xs text-muted-foreground">
          {ws.waha && <span>Last changed {fmtDateTime(ws.waha.updatedAt)}</span>}
          {ws.waha?.apiKeyConfigured && <Button size="sm" variant="ghost" onClick={() => confirm("Remove the stored WAHA API key?") && run(() => call("set_waha", { workspaceId: ws.id, baseUrl: ws.waha!.baseUrl, session: ws.waha!.session, apiKey: "" }), "API key removed.")}>Remove API key</Button>}
          {ws.waha && <Button size="sm" variant="ghost" className="text-destructive" onClick={() => confirm("Stop managing WAHA for this workspace? Devices keep their last settings and customers can edit them again.") && run(() => call("clear_waha", { workspaceId: ws.id }), "WAHA connection removed.")}>Stop managing</Button>}
        </div>
        <Notice msg={msg} />
      </CardContent>
    </Card>
  );
}

// ---- members ----

function MembersCard({ ws, reload }: { ws: Workspace; reload: () => void }) {
  const { msg, busy, run } = useAction(reload);
  const [email, setEmail] = useState("");
  const [role, setRole] = useState("member");
  return (
    <Card>
      <CardHeader><CardTitle>Members</CardTitle><CardDescription>Users who can see this workspace in the WASync web app.</CardDescription></CardHeader>
      <CardContent className="grid gap-4">
        <form className="flex flex-wrap items-end gap-2" onSubmit={async (e) => { e.preventDefault(); if (await run(() => call("add_member", { workspaceId: ws.id, email, role }), `Added ${email}.`)) setEmail(""); }}>
          <div className="grid gap-1.5"><Label htmlFor="m-email">User email</Label><Input id="m-email" type="email" className="w-64" value={email} onChange={(e) => setEmail(e.target.value)} required /></div>
          <div className="grid gap-1.5"><Label htmlFor="m-role">Role</Label>
            <Select id="m-role" className="w-32" value={role} onChange={(e) => setRole(e.target.value)}>
              <option value="member">member</option><option value="admin">admin</option><option value="owner">owner</option>
            </Select>
          </div>
          <Button type="submit" variant="outline" disabled={busy}>Add or update</Button>
        </form>
        <Notice msg={msg} />
        <Table>
          <thead><tr><Th>Email</Th><Th>Role</Th><Th /></tr></thead>
          <tbody>
            {ws.members.map((m) => (
              <tr key={m.userId}>
                <Td>{m.email ?? m.userId}</Td>
                <Td><Badge>{m.role}</Badge></Td>
                <Td className="text-right">
                  {m.userId !== ws.ownerId && <Button size="sm" variant="ghost" onClick={() => run(() => call("remove_member", { workspaceId: ws.id, userId: m.userId }), "Removed.")}>Remove</Button>}
                </Td>
              </tr>
            ))}
          </tbody>
        </Table>
      </CardContent>
    </Card>
  );
}

// ---- API ----

function ApiCard({ ws, reload }: { ws: Workspace; reload: () => void }) {
  const { msg, busy, run } = useAction(reload);
  const [limit, setLimit] = useState(ws.apiDailyLimit === null ? "" : String(ws.apiDailyLimit));
  return (
    <Card>
      <CardHeader><CardTitle>API</CardTitle><CardDescription>How many messages each API token of this customer may send in 24 hours, campaigns included. 0 turns off sending through the API.</CardDescription></CardHeader>
      <CardContent className="grid gap-4">
        <form className="flex flex-wrap items-end gap-2" onSubmit={(e) => { e.preventDefault(); run(() => call("set_api_limit", { workspaceId: ws.id, dailyLimit: limit === "" ? null : Number(limit) }), "Saved."); }}>
          <div className="grid gap-1.5"><Label htmlFor="api-limit">Daily limit per token</Label><Input id="api-limit" type="number" min={0} max={1000000} step={1} className="w-48" placeholder="1000 (default)" value={limit} onChange={(e) => setLimit(e.target.value)} /></div>
          <Button type="submit" variant="outline" disabled={busy}>Save</Button>
        </form>
        <Notice msg={msg} />
      </CardContent>
    </Card>
  );
}

// ---- usage ----

function UsageCard({ ws }: { ws: Workspace }) {
  const days = [...ws.usage].reverse();
  const max = Math.max(1, ...days.map((d) => d.sent));
  return (
    <Card>
      <CardHeader><CardTitle>Messages sent</CardTitle><CardDescription>Last 31 days with activity.</CardDescription></CardHeader>
      <CardContent>
        {days.length === 0 ? <p className="text-sm text-muted-foreground">No messages sent yet.</p> : (
          <div className="flex h-32 items-end gap-1">
            {days.map((d) => (
              <div key={d.day} className="flex h-full flex-1 flex-col items-center justify-end gap-1" title={`${d.day}: ${d.sent}`}>
                <div className="w-full max-w-6 rounded-t bg-primary" style={{ height: `${(d.sent / max) * 100}%`, minHeight: 2 }} />
                <span className="text-[10px] text-muted-foreground">{d.day.slice(8)}</span>
              </div>
            ))}
          </div>
        )}
      </CardContent>
    </Card>
  );
}
