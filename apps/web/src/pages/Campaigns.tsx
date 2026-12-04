import { useEffect, useMemo, useState } from "react";
import { Ban, CalendarClock, ChevronRight, Megaphone, Pause, Play, Plus, Send, XCircle } from "lucide-react";
import { backend, ApiError } from "@/lib/api";
import { navigate } from "@/lib/router";
import type { Campaign, Template, WorkerStatus } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { formatWhen, NewCampaign } from "@/components/NewCampaign";
import { CountChips, isScheduled, ProgressRing, StatusPill, Thumb, timeLeft, totals } from "@/components/CampaignVisuals";
import { cn } from "@wasync/ui/utils";

type Action = "start" | "pause" | "resume" | "cancel";

export function useCampaignAction(onDone: () => void) {
  const [err, setErr] = useState<string | null>(null);
  const act = (id: number, a: Action) => {
    if (a === "cancel" && !confirm("Cancel this campaign? Messages not sent yet will not be sent.")) return;
    setErr(null);
    backend.campaignAction(id, a).then(onDone).catch((e: ApiError) => setErr(e.message));
  };
  return { err, act };
}

export function CampaignActions({ c, act, size = "sm" }: { c: Campaign; act: (id: number, a: Action) => void; size?: "sm" | "default" }) {
  return (
    <div className="flex flex-wrap gap-1.5" onClick={(e) => e.stopPropagation()}>
      {c.status === "draft" && <Button size={size} variant={isScheduled(c) ? "outline" : "default"} onClick={() => act(c.id, "start")}><Play className="h-3.5 w-3.5" /> {isScheduled(c) ? "Start now" : "Start"}</Button>}
      {c.status === "running" && <Button size={size} variant="outline" onClick={() => act(c.id, "pause")}><Pause className="h-3.5 w-3.5" /> Pause</Button>}
      {c.status === "paused" && <Button size={size} onClick={() => act(c.id, "resume")}><Play className="h-3.5 w-3.5" /> Resume</Button>}
      {["draft", "running", "paused"].includes(c.status) && (
        <Button size={size} variant="ghost" onClick={() => act(c.id, "cancel")}><Ban className="h-3.5 w-3.5" /> Cancel</Button>
      )}
    </div>
  );
}

function CampaignCard({ c, body, recipients, act, highlight }: { c: Campaign; body?: string; recipients?: number; act: (id: number, a: Action) => void; highlight?: boolean }) {
  const { total } = totals(c);
  const open = () => navigate(`/campaigns/${c.id}`);
  return (
    <div role="link" tabIndex={0} onClick={open} onKeyDown={(e) => e.key === "Enter" && open()}
      className={cn("group grid cursor-pointer gap-3 rounded-xl border bg-card p-4 shadow-sm transition hover:border-primary/50 hover:shadow-md",
        highlight ? "border-primary ring-2 ring-primary/20" : "border-border")}>
      <div className="flex items-start gap-3">
        <Thumb c={c} />
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <h3 className="truncate font-semibold">{c.name}</h3>
            <ChevronRight className="ml-auto h-4 w-4 shrink-0 text-muted-foreground opacity-0 transition group-hover:opacity-100" />
          </div>
          <div className="mt-0.5 flex items-center gap-2">
            <StatusPill status={c.status} scheduledAt={c.scheduledAt} />
            <span className="text-xs text-muted-foreground">
              {total ? `${total} recipients` : recipients !== undefined ? `${recipients} recipients` : ""}
              {c.status === "running" && timeLeft(c) ? ` · ${timeLeft(c)}` : ""}
            </span>
          </div>
        </div>
      </div>
      {body && <p className="line-clamp-2 rounded-md bg-muted/60 px-3 py-2 text-sm text-muted-foreground">{body}</p>}
      <div className="flex items-center gap-4">
        <ProgressRing c={c} size={64} />
        <div className="grid flex-1 gap-2">
          {total ? <CountChips c={c} />
            : isScheduled(c) ? <span className="flex items-center gap-1.5 text-sm font-medium text-primary"><CalendarClock className="h-4 w-4" /> Starts {formatWhen(c.scheduledAt!)}</span>
            : <span className={cn("text-sm", c.scheduleError && c.status === "draft" ? "text-destructive" : "text-muted-foreground")}>
                {c.status === "cancelled" ? "Cancelled before sending." : c.scheduleError || "Not started yet. Press Start to begin sending."}
              </span>}
          <CampaignActions c={c} act={act} />
        </div>
      </div>
    </div>
  );
}

const FILTERS = [
  { id: "all", label: "All" },
  { id: "active", label: "Sending & paused" },
  { id: "draft", label: "Drafts & scheduled" },
  { id: "done", label: "Finished" },
] as const;
type Filter = (typeof FILTERS)[number]["id"];

function Stat({ icon: Icon, label, value, tone }: { icon: typeof Send; label: string; value: number | string; tone: string }) {
  return (
    <Card>
      <CardContent className="flex items-center gap-3 p-4">
        <div className={cn("grid h-10 w-10 place-items-center rounded-lg", tone)}><Icon className="h-5 w-5" /></div>
        <div><div className="text-2xl font-semibold tabular-nums">{value}</div><div className="text-xs text-muted-foreground">{label}</div></div>
      </CardContent>
    </Card>
  );
}

export function CampaignsPage({ worker }: { worker?: WorkerStatus | null }) {
  const [campaigns, setCampaigns] = useState<Campaign[]>([]);
  const [templates, setTemplates] = useState<Template[]>([]);
  const [sizes, setSizes] = useState<Record<number, number>>({});
  const [creating, setCreating] = useState(false);
  const [flash, setFlash] = useState<{ id: number; text: string } | null>(null);
  const [filter, setFilter] = useState<Filter>("all");

  const reload = () => {
    backend.campaigns().then(setCampaigns).catch(() => {});
    backend.templates().then(setTemplates).catch(() => {});
    backend.lists().then((ls) => setSizes(Object.fromEntries(ls.map((l) => [l.id, l.contactCount])))).catch(() => {});
  };
  const { err, act } = useCampaignAction(reload);
  useEffect(reload, [worker?.updatedAt]);
  const active = campaigns.some((c) => c.status === "running");
  const scheduled = campaigns.some(isScheduled);
  useEffect(() => {
    if (!active && !scheduled) return;
    const t = setInterval(() => backend.campaigns().then(setCampaigns).catch(() => {}), active ? 3000 : 15000);
    return () => clearInterval(t);
  }, [active, scheduled]);

  const bodies = useMemo(() => Object.fromEntries(templates.map((t) => [t.id, t.body])), [templates]);
  const shown = campaigns.filter((c) =>
    filter === "all" ? true : filter === "active" ? ["running", "paused"].includes(c.status) : filter === "draft" ? c.status === "draft" : ["completed", "cancelled"].includes(c.status));
  const sum = (f: (c: Campaign) => number) => campaigns.reduce((a, c) => a + f(c), 0);

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold">Campaigns</h1>
          <p className="text-sm text-muted-foreground">{backend.target === "cloud"
            ? "Sending happens in the WASync cloud, even when your computer is off."
            : "Sending happens on this computer while WASync is running, even with this tab closed."}</p>
        </div>
        {!creating && <Button onClick={() => { setFlash(null); setCreating(true); }}><Plus className="h-4 w-4" /> New campaign</Button>}
      </div>

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
        <Stat icon={Megaphone} label="Sending now" value={campaigns.filter((c) => c.status === "running").length} tone="bg-primary/10 text-primary" />
        <Stat icon={CalendarClock} label="Scheduled" value={campaigns.filter(isScheduled).length} tone="bg-primary/10 text-primary" />
        <Stat icon={Send} label="Sent today" value={worker?.sentToday ?? "–"} tone="bg-primary/10 text-primary" />
        <Stat icon={Pause} label="Waiting to send" value={sum((c) => c.counts.pending)} tone="bg-warning/20 text-foreground" />
        <Stat icon={XCircle} label="Failed (all time)" value={sum((c) => c.counts.failed)} tone="bg-destructive/10 text-destructive" />
      </div>

      {creating && (
        <NewCampaign
          onCancel={() => setCreating(false)}
          onCreated={(id, outcome) => {
            setCreating(false);
            setFlash({ id, text: outcome === "started" ? "Campaign started. Open it to watch each message go out."
              : outcome === "scheduled" ? "Campaign scheduled. It starts by itself at the time you picked; you can still start it now or cancel it."
              : "Saved as a draft. Press Start when you're ready." });
            reload();
          }}
        />
      )}
      {flash && <p className="rounded-md border border-primary/30 bg-primary/5 px-3 py-2 text-sm">{flash.text}</p>}
      {err && <p className="text-sm text-destructive">{err}</p>}

      <div className="flex flex-wrap gap-1 rounded-lg bg-muted p-1 text-sm w-fit" role="tablist">
        {FILTERS.map((f) => (
          <button key={f.id} role="tab" aria-selected={filter === f.id} onClick={() => setFilter(f.id)}
            className={cn("rounded-md px-3 py-1.5", filter === f.id ? "bg-card font-medium shadow-sm" : "text-muted-foreground")}>{f.label}</button>
        ))}
      </div>

      {shown.length ? (
        <div className="grid gap-4 md:grid-cols-2">
          {shown.map((c) => <CampaignCard key={c.id} c={c} body={bodies[c.templateId]} recipients={sizes[c.listId]} act={act} highlight={c.id === flash?.id} />)}
        </div>
      ) : (
        <div className="grid place-items-center gap-3 rounded-xl border border-dashed border-border py-14 text-center">
          <div className="grid h-12 w-12 place-items-center rounded-full bg-primary/10 text-primary"><Megaphone className="h-6 w-6" /></div>
          <div>
            <p className="font-medium">{campaigns.length ? "No campaigns here" : "No campaigns yet"}</p>
            <p className="text-sm text-muted-foreground">Upload your contacts, write a message, add an image and send.</p>
          </div>
          {!creating && <Button onClick={() => setCreating(true)}><Plus className="h-4 w-4" /> New campaign</Button>}
        </div>
      )}
    </div>
  );
}

// Compact list used on the dashboard.
export function CampaignTable({ campaigns, onChange }: { campaigns: Campaign[]; onChange: () => void }) {
  const { err, act } = useCampaignAction(onChange);
  if (!campaigns.length) return <p className="text-sm text-muted-foreground">No campaigns yet.</p>;
  return (
    <div className="grid gap-2">
      {err && <p className="text-sm text-destructive">{err}</p>}
      {campaigns.map((c) => (
        <div key={c.id} role="link" tabIndex={0} onClick={() => navigate(`/campaigns/${c.id}`)}
          className="flex cursor-pointer flex-wrap items-center gap-3 rounded-lg border border-border p-3 hover:bg-muted/40">
          <Thumb c={c} size="h-10 w-10" />
          <div className="min-w-40 flex-1">
            <div className="font-medium">{c.name}</div>
            <StatusPill status={c.status} scheduledAt={c.scheduledAt} />
          </div>
          <ProgressRing c={c} size={48} />
          <div className="min-w-48"><CountChips c={c} /></div>
          <CampaignActions c={c} act={act} />
        </div>
      ))}
    </div>
  );
}
