import type { WorkerStatus } from "@/lib/types";
import { stateLabel } from "@/lib/status";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";

export function QueuePage({ worker }: { worker: WorkerStatus | null }) {
  return (
    <div className="flex flex-col gap-6">
      <h1 className="text-2xl font-semibold">Queue status</h1>
      <Card>
        <CardHeader><CardTitle>{worker ? stateLabel[worker.state] : "Loading…"}</CardTitle></CardHeader>
        <CardContent className="grid gap-2 text-sm">
          <Row k="Messages waiting" v={worker?.pending} />
          <Row k="Sent today" v={worker?.sentToday} />
          <Row k="Active campaign" v={worker?.activeCampaignId ?? "–"} />
          <Row k="Detail" v={worker?.detail || "–"} />
          <p className="pt-2 text-muted-foreground">
            The queue runs inside the WASync app, not in this tab. If WAHA, the internet or the license server is unreachable, sending pauses and resumes on its own.
            Messages whose outcome is unknown are never resent automatically.
          </p>
        </CardContent>
      </Card>
    </div>
  );
}

const Row = ({ k, v }: { k: string; v: unknown }) => (
  <div className="flex justify-between border-b border-border py-1"><span className="text-muted-foreground">{k}</span><span>{String(v ?? "–")}</span></div>
);
