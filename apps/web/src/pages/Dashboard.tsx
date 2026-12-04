import { useEffect, useState } from "react";
import { backend } from "@/lib/api";
import type { Campaign, WorkerStatus } from "@/lib/types";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { CampaignTable } from "./Campaigns";

export function DashboardPage({ worker }: { worker: WorkerStatus | null }) {
  const [campaigns, setCampaigns] = useState<Campaign[]>([]);
  useEffect(() => { backend.campaigns().then(setCampaigns).catch(() => {}); }, [worker?.updatedAt]);
  const running = campaigns.filter((c) => c.status === "running").length;

  return (
    <div className="flex flex-col gap-6">
      <div>
        <h1 className="text-2xl font-semibold">Dashboard</h1>
        <p className="text-sm text-muted-foreground">
          {backend.target === "cloud"
            ? "Campaigns run in the WASync cloud. You can close this tab or turn your computer off; sending continues."
            : "Campaigns run in the background on this computer. Closing the browser does not stop them; shutting the computer down or letting it sleep does."}
        </p>
      </div>
      <div className="grid gap-4 sm:grid-cols-3">
        <Stat title="Running campaigns" value={running} />
        <Stat title="Messages waiting" value={worker?.pending ?? "–"} />
        <Stat title="Sent today" value={worker?.sentToday ?? "–"} />
      </div>
      <Card>
        <CardHeader><CardTitle>Recent campaigns</CardTitle></CardHeader>
        <CardContent><CampaignTable campaigns={campaigns.slice(0, 5)} onChange={() => backend.campaigns().then(setCampaigns)} /></CardContent>
      </Card>
    </div>
  );
}

function Stat({ title, value }: { title: string; value: number | string }) {
  return (
    <Card>
      <CardHeader><CardDescription>{title}</CardDescription><CardTitle className="text-3xl">{value}</CardTitle></CardHeader>
    </Card>
  );
}
