import { useEffect, useState } from "react";
import { backend } from "@/lib/api";
import type { AppStatus } from "@/lib/types";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";

export function AboutPage() {
  const [s, setS] = useState<AppStatus | null>(null);
  useEffect(() => { backend.status().then(setS).catch(() => {}); }, []);
  return (
    <Card>
      <CardHeader><CardTitle>About WASync</CardTitle></CardHeader>
      <CardContent className="grid gap-2 text-sm">
        <p>Version {s?.version ?? "…"} · {s?.edition ?? ""} edition · running {backend.target === "local" ? "on this computer" : "in the cloud"}</p>
        <p className="text-muted-foreground">{backend.target === "cloud"
          ? "WASync sends WhatsApp campaigns through your workspace's WAHA server. Contacts and messages of web campaigns are stored in your workspace in the WASync cloud."
          : "WASync sends WhatsApp campaigns through your own WAHA server. Your contacts and messages stay on this computer unless you turn on cloud sync."}</p>
      </CardContent>
    </Card>
  );
}
