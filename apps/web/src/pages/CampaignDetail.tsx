import { useEffect, useState } from "react";
import { ArrowLeft, CalendarClock, Search, X } from "lucide-react";
import { backend } from "@/lib/api";
import { navigate } from "@/lib/router";
import type { Campaign, RecipientPage, WorkerStatus } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Bubble, CountChips, isScheduled, ProgressRing, RECIPIENT_STATUS, StatusPill, Thumb, timeLeft, totals } from "@/components/CampaignVisuals";
import { formatWhen } from "@/components/NewCampaign";
import { CampaignActions, useCampaignAction } from "./Campaigns";
import { cn } from "@wasync/ui/utils";

const PAGE = 50;
const fmt = (ms?: number | null) => (ms ? new Date(ms).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" }) : "");
const ago = (ms: number) => {
  const s = Math.round((Date.now() - ms) / 1000);
  return s < 60 ? "just now" : s < 3600 ? `${Math.round(s / 60)} min ago` : s < 86400 ? `${Math.round(s / 3600)} h ago` : fmt(ms);
};

const toInput = (ms: number) => {
  const d = new Date(ms - new Date(ms).getTimezoneOffset() * 60000);
  return d.toISOString().slice(0, 16);
};

// Start time of a draft: shown, changed or removed.
function ScheduleBox({ c, onChange }: { c: Campaign; onChange: () => void }) {
  const [editing, setEditing] = useState(false);
  const [at, setAt] = useState(() => toInput(c.scheduledAt ?? Date.now() + 86400000));
  const [err, setErr] = useState("");
  const save = (v: number | null) => {
    setErr("");
    backend.scheduleCampaign(c.id, v).then(() => { setEditing(false); onChange(); }).catch((e) => setErr(e.message));
  };
  return (
    <Card>
      <CardContent className="flex flex-wrap items-center gap-3 p-4 text-sm">
        <CalendarClock className="h-5 w-5 text-primary" />
        {editing ? (
          <>
            <Input type="datetime-local" className="w-56" value={at} min={toInput(Date.now())} onChange={(e) => setAt(e.target.value)} />
            <Button size="sm" onClick={() => save(new Date(at).getTime())}>Save time</Button>
            <Button size="sm" variant="ghost" onClick={() => setEditing(false)}>Cancel</Button>
          </>
        ) : isScheduled(c) ? (
          <>
            <span className="flex-1"><b>Starts {formatWhen(c.scheduledAt!)}</b> <span className="text-muted-foreground">by itself{backend.target === "cloud" ? ", in the cloud" : ", if WASync is running on this computer (otherwise when it next opens)"}.</span></span>
            <Button size="sm" variant="outline" onClick={() => { setAt(toInput(c.scheduledAt!)); setEditing(true); }}>Change time</Button>
            <Button size="sm" variant="ghost" onClick={() => save(null)}><X className="h-3.5 w-3.5" /> Don't schedule</Button>
          </>
        ) : (
          <>
            <span className={cn("flex-1", c.scheduleError ? "text-destructive" : "text-muted-foreground")}>{c.scheduleError || "Not scheduled. Start it now, or pick a time for it to start by itself."}</span>
            <Button size="sm" variant="outline" onClick={() => setEditing(true)}>Schedule…</Button>
          </>
        )}
        {err && <p className="basis-full text-destructive">{err}</p>}
      </CardContent>
    </Card>
  );
}

function Timeline({ c }: { c: Campaign }) {
  const steps = [
    { label: "Created", at: c.createdAt, done: true },
    ...(isScheduled(c) ? [{ label: "Scheduled to start", at: c.scheduledAt, done: false }] : []),
    { label: c.status === "paused" ? "Started (paused now)" : "Started", at: c.startedAt, done: !!c.startedAt },
    { label: c.status === "cancelled" ? "Cancelled" : "Finished", at: c.completedAt, done: !!c.completedAt },
  ];
  return (
    <ol className="grid gap-3">
      {steps.map((s, i) => (
        <li key={s.label} className="flex items-start gap-3">
          <div className="flex flex-col items-center">
            <span className={cn("mt-0.5 h-3 w-3 rounded-full border-2", s.done ? "border-primary bg-primary" : "border-border bg-card")} />
            {i < steps.length - 1 && <span className={cn("h-6 w-0.5", steps[i + 1].done ? "bg-primary" : "bg-border")} />}
          </div>
          <div className="-mt-0.5 text-sm">
            <div className={s.done ? "font-medium" : "text-muted-foreground"}>{s.label}</div>
            {s.at ? <div className="text-xs text-muted-foreground">{fmt(s.at)}</div> : null}
          </div>
        </li>
      ))}
    </ol>
  );
}

export function CampaignDetailPage({ id, worker }: { id: number; worker?: WorkerStatus | null }) {
  const [c, setC] = useState<Campaign | null>(null);
  const [body, setBody] = useState("");
  const [missing, setMissing] = useState(false);
  const [status, setStatus] = useState("");
  const [q, setQ] = useState("");
  const [offset, setOffset] = useState(0);
  const [page, setPage] = useState<RecipientPage | null>(null);

  const load = () => {
    backend.campaign(id).then((x) => {
      setC(x);
      backend.templates().then((ts) => setBody(ts.find((t) => t.id === x.templateId)?.body ?? "")).catch(() => {});
    }).catch(() => setMissing(true));
  };
  const loadRecipients = () => backend.recipients(id, { status, q, limit: PAGE, offset }).then(setPage).catch(() => {});
  const { err, act } = useCampaignAction(() => { load(); loadRecipients(); });

  useEffect(load, [id, worker?.updatedAt]);
  useEffect(() => { const t = setTimeout(loadRecipients, 200); return () => clearTimeout(t); }, [id, status, q, offset, worker?.updatedAt]);
  const running = c?.status === "running";
  const scheduled = !!c && isScheduled(c);
  useEffect(() => {
    if (!running && !scheduled) return;
    const t = setInterval(() => { load(); loadRecipients(); }, running ? 3000 : 15000);
    return () => clearInterval(t);
  }, [running, scheduled, status, q, offset]);

  if (missing) return <p className="text-sm text-muted-foreground">Campaign not found. <a className="underline" href="/campaigns" onClick={(e) => { e.preventDefault(); navigate("/campaigns"); }}>Back to campaigns</a></p>;
  if (!c) return <p className="text-sm text-muted-foreground">Loading…</p>;

  const k = c.counts;
  const { total } = totals(c);
  const started = total > 0;
  const tabs = started
    ? [
        { id: "", label: "All", n: total },
        { id: "sent", label: "Sent", n: k.sent },
        { id: "pending", label: "Waiting", n: k.pending },
        { id: "failed", label: "Failed", n: k.failed },
        { id: "unknown", label: "Unknown", n: k.unknown },
        { id: "skipped", label: "Skipped", n: k.skipped },
        { id: "cancelled", label: "Cancelled", n: k.cancelled },
      ].filter((t) => t.id === "" || t.n > 0)
    : [];

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-wrap items-start gap-4">
        <Button variant="ghost" size="sm" onClick={() => navigate("/campaigns")}><ArrowLeft className="h-4 w-4" /> Campaigns</Button>
      </div>
      <div className="flex flex-wrap items-center gap-4">
        <Thumb c={c} size="h-14 w-14" />
        <div className="min-w-0 flex-1">
          <h1 className="truncate text-2xl font-semibold">{c.name}</h1>
          <div className="mt-1 flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
            <StatusPill status={c.status} scheduledAt={c.scheduledAt} />
            <span>{Math.round(c.minDelayMs / 1000)}–{Math.round(c.maxDelayMs / 1000)} s between messages</span>
            {running && timeLeft(c) && <span>· {timeLeft(c)}</span>}
          </div>
        </div>
        <CampaignActions c={c} act={act} size="default" />
      </div>
      {err && <p className="text-sm text-destructive">{err}</p>}
      {c.status === "draft" && <ScheduleBox key={c.scheduledAt ?? 0} c={c} onChange={load} />}

      <div className="grid gap-4 lg:grid-cols-3">
        <Card className="lg:col-span-2">
          <CardContent className="flex flex-wrap items-center gap-6 p-5">
            <ProgressRing c={c} size={120} />
            <div className="grid flex-1 gap-3">
              <div className="text-sm">
                <span className="text-3xl font-semibold tabular-nums">{k.sent}</span>
                <span className="text-muted-foreground"> of {total || "–"} sent</span>
              </div>
              {started ? <CountChips c={c} /> : <p className="text-sm text-muted-foreground">{isScheduled(c) ? `Messages are queued when it starts, ${formatWhen(c.scheduledAt!)}.` : "Messages are queued when you press Start."}</p>}
              {k.unknown > 0 && <p className="text-xs text-muted-foreground">"Unknown" means WASync stopped while sending, so it can't tell whether WhatsApp got it. These are never resent automatically.</p>}
            </div>
          </CardContent>
        </Card>
        <Card>
          <CardHeader className="pb-2"><CardTitle className="text-base">Timeline</CardTitle></CardHeader>
          <CardContent><Timeline c={c} /></CardContent>
        </Card>
      </div>

      <div className="grid gap-4 lg:grid-cols-3">
        <Card>
          <CardHeader className="pb-2"><CardTitle className="text-base">Message</CardTitle><CardDescription>Highlighted parts are filled in for each person.</CardDescription></CardHeader>
          <CardContent><Bubble text={body} imageId={c.attachmentId || undefined} highlightVars /></CardContent>
        </Card>

        <Card className="lg:col-span-2">
          <CardHeader className="gap-3 pb-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <CardTitle className="text-base">Recipients</CardTitle>
              <div className="relative">
                <Search className="pointer-events-none absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
                <Input className="w-56 pl-8" placeholder="Search name or number" value={q} onChange={(e) => { setOffset(0); setQ(e.target.value); }} />
              </div>
            </div>
            {tabs.length > 0 && (
              <div className="flex flex-wrap gap-1 text-sm" role="tablist">
                {tabs.map((t) => (
                  <button key={t.id} role="tab" aria-selected={status === t.id} onClick={() => { setOffset(0); setStatus(t.id); }}
                    className={cn("rounded-full border px-3 py-1", status === t.id ? "border-primary bg-primary/10 font-medium text-primary" : "border-border text-muted-foreground hover:bg-muted")}>
                    {t.label} <span className="tabular-nums opacity-70">{t.n}</span>
                  </button>
                ))}
              </div>
            )}
          </CardHeader>
          <CardContent>
            <div className="divide-y divide-border">
              {(page?.items ?? []).map((r) => {
                const s = RECIPIENT_STATUS[r.status];
                return (
                  <div key={r.phone} className="flex items-center gap-3 py-2.5">
                    <div className="grid h-9 w-9 shrink-0 place-items-center rounded-full bg-muted text-sm font-medium uppercase">{(r.name || "#").slice(0, 1)}</div>
                    <div className="min-w-0 flex-1">
                      <div className="truncate text-sm font-medium">{r.name || r.phone}</div>
                      <div className="truncate text-xs text-muted-foreground">{r.name ? r.phone : ""}{r.error ? `${r.name ? " · " : ""}${r.error}` : ""}</div>
                    </div>
                    <div className="text-right">
                      <div className={cn("flex items-center justify-end gap-1 text-sm", s.cls)}><s.Icon className="h-4 w-4" /> {s.label}</div>
                      {r.status !== "draft" && <div className="text-xs text-muted-foreground">{ago(r.sentAt ?? r.updatedAt)}</div>}
                    </div>
                  </div>
                );
              })}
              {page && !page.items.length && <p className="py-6 text-center text-sm text-muted-foreground">No recipients match.</p>}
            </div>
            {page && page.total > PAGE && (
              <div className="flex items-center justify-between pt-3 text-sm text-muted-foreground">
                <span>{offset + 1}–{Math.min(offset + PAGE, page.total)} of {page.total}</span>
                <div className="flex gap-2">
                  <Button size="sm" variant="outline" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - PAGE))}>Previous</Button>
                  <Button size="sm" variant="outline" disabled={offset + PAGE >= page.total} onClick={() => setOffset(offset + PAGE)}>Next</Button>
                </div>
              </div>
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
