import { useEffect, useState } from "react";
import { Play, Pause, X, Plus, Image as ImageIcon } from "lucide-react";
import { backend, ApiError } from "@/lib/api";
import type { Campaign, WorkerStatus } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { NewCampaign } from "@/components/NewCampaign";

const STATUS: Record<Campaign["status"], { label: string; tone: "default" | "success" | "warning" | "danger" }> = {
  draft: { label: "Draft", tone: "default" },
  running: { label: "Sending", tone: "success" },
  paused: { label: "Paused", tone: "warning" },
  completed: { label: "Done", tone: "default" },
  cancelled: { label: "Cancelled", tone: "danger" },
};

function Progress({ c, recipients }: { c: Campaign; recipients?: number }) {
  const k = c.counts;
  const total = k.pending + k.sent + k.failed + k.unknown + k.skipped + k.cancelled;
  if (!total) {
    return <span className="text-xs text-muted-foreground">{recipients !== undefined ? `${recipients} recipients` : "–"}{c.status === "draft" ? " · not started" : ""}</span>;
  }
  const done = total - k.pending;
  const pct = total ? Math.round((done / total) * 100) : 0;
  return (
    <div className="grid min-w-40 gap-1">
      <div className="h-2 overflow-hidden rounded-full bg-muted" role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100}>
        <div className="h-full bg-primary transition-all" style={{ width: `${pct}%` }} />
      </div>
      <div className="flex flex-wrap gap-x-2 text-xs text-muted-foreground">
        <span>{k.sent} of {total} sent</span>
        {k.failed > 0 && <span className="text-destructive">{k.failed} failed</span>}
        {k.skipped > 0 && <span>{k.skipped} skipped</span>}
        {k.unknown > 0 && <span title="Delivery outcome unknown (e.g. the app closed mid-send). Not resent automatically.">{k.unknown} unknown</span>}
      </div>
    </div>
  );
}

export function CampaignTable({ campaigns, onChange, highlight }: { campaigns: Campaign[]; onChange: () => void; highlight?: number }) {
  const [err, setErr] = useState<string | null>(null);
  const [sizes, setSizes] = useState<Record<number, number>>({});
  useEffect(() => {
    backend.lists().then((ls) => setSizes(Object.fromEntries(ls.map((l) => [l.id, l.contactCount])))).catch(() => {});
  }, [campaigns.length]);
  const act = (id: number, a: "start" | "pause" | "resume" | "cancel") => {
    if (a === "cancel" && !confirm("Cancel this campaign? Messages not sent yet will not be sent.")) return;
    setErr(null);
    backend.campaignAction(id, a).then(onChange).catch((e: ApiError) => setErr(e.message));
  };
  if (!campaigns.length) return <p className="text-sm text-muted-foreground">No campaigns yet.</p>;
  return (
    <div className="overflow-x-auto">
      {err && <p className="mb-2 text-sm text-destructive">{err}</p>}
      <table className="w-full text-sm">
        <thead className="text-left text-muted-foreground">
          <tr><th className="py-2">Name</th><th>Status</th><th>Progress</th><th /></tr>
        </thead>
        <tbody>
          {campaigns.map((c) => (
            <tr key={c.id} className={`border-t border-border ${c.id === highlight ? "bg-primary/5" : ""}`}>
              <td className="py-2 pr-3 font-medium">
                <span className="inline-flex items-center gap-1.5">{c.name}{c.attachmentId ? <ImageIcon className="h-3.5 w-3.5 text-muted-foreground" aria-label="with image" /> : null}</span>
                {c.mode === "cloud" && <Badge className="ml-2">Cloud</Badge>}
              </td>
              <td className="pr-3"><Badge tone={STATUS[c.status].tone}>{STATUS[c.status].label}</Badge></td>
              <td className="py-2 pr-3"><Progress c={c} recipients={sizes[c.listId]} /></td>
              <td>
                <div className="flex justify-end gap-1 py-1">
                  {c.status === "draft" && <Button size="sm" onClick={() => act(c.id, "start")}><Play className="h-3 w-3" /> Start</Button>}
                  {c.status === "running" && <Button size="sm" variant="outline" onClick={() => act(c.id, "pause")}><Pause className="h-3 w-3" /> Pause</Button>}
                  {c.status === "paused" && <Button size="sm" onClick={() => act(c.id, "resume")}><Play className="h-3 w-3" /> Resume</Button>}
                  {["draft", "running", "paused"].includes(c.status) && (
                    <Button size="sm" variant="ghost" onClick={() => act(c.id, "cancel")} aria-label="Cancel campaign"><X className="h-3 w-3" /></Button>
                  )}
                </div>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function CampaignsPage({ worker }: { worker?: WorkerStatus | null }) {
  const [campaigns, setCampaigns] = useState<Campaign[]>([]);
  const [creating, setCreating] = useState(false);
  const [flash, setFlash] = useState<{ id: number; text: string } | null>(null);

  const reload = () => { backend.campaigns().then(setCampaigns).catch(() => {}); };
  // Refresh whenever the worker reports progress (server-sent events).
  useEffect(reload, [worker?.updatedAt]);
  // Fallback while something is sending, in case events are delayed.
  const active = campaigns.some((c) => c.status === "running");
  useEffect(() => {
    if (!active) return;
    const t = setInterval(reload, 3000);
    return () => clearInterval(t);
  }, [active]);

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-2xl font-semibold">Campaigns</h1>
        {!creating && <Button onClick={() => { setFlash(null); setCreating(true); }}><Plus className="h-4 w-4" /> New campaign</Button>}
      </div>
      {creating && (
        <NewCampaign
          onCancel={() => setCreating(false)}
          onCreated={(id, started) => {
            setCreating(false);
            setFlash({ id, text: started ? "Campaign started. It keeps sending in the background, even if you close this tab." : "Saved as a draft. Press Start when you're ready." });
            reload();
          }}
        />
      )}
      {flash && <p className="rounded-md border border-primary/30 bg-primary/5 px-3 py-2 text-sm">{flash.text}</p>}
      <Card>
        <CardHeader><CardTitle>All campaigns</CardTitle><CardDescription>Sending happens on this computer while WASync is running.</CardDescription></CardHeader>
        <CardContent><CampaignTable campaigns={campaigns} onChange={reload} highlight={flash?.id} /></CardContent>
      </Card>
    </div>
  );
}
