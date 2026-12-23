// STOP replies and the numbers that must not be messaged (web app only).
import { useEffect, useState } from "react";
import { Loader2 } from "lucide-react";
import { backend } from "@/lib/api";
import type { OptOuts as Data } from "@/lib/types";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";

export default function OptOuts() {
  const [d, setD] = useState<Data | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const run = async (f: () => Promise<Data>) => {
    setBusy(true);
    setError("");
    try {
      setD(await f());
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };
  useEffect(() => { run(backend.optOuts!); }, []);
  const turnOn = () =>
    confirm("Turn on automatic STOP replies? WhatsApp reconnects for a few seconds. Your phone stays linked.") && run(backend.turnOnStopReplies!);
  const allow = (phone: string) =>
    confirm(`Allow messages to ${phone} again?`) && run(async () => { await backend.removeOptOut!(phone); return backend.optOuts!(); });

  return (
    <Card>
      <CardHeader className="flex-row flex-wrap items-start justify-between gap-3">
        <div className="grid min-w-0 flex-1 basis-72 gap-1">
          <CardTitle className="flex items-center gap-2">People who opted out {d?.automatic === "on" && <Badge tone="success">Automatic STOP on</Badge>}</CardTitle>
          <CardDescription>
            {d?.automatic === "on" ? "Anyone you messaged who replies STOP is added here and gets nothing more from the web app or API. If they reply START, they are removed."
              : d?.automatic === "off" ? "Turn on automatic STOP so that anyone who replies STOP gets nothing more from the web app or API."
              : "These numbers get nothing from campaigns or the API."}
          </CardDescription>
        </div>
        {d?.automatic === "off" && <Button size="sm" disabled={busy} onClick={turnOn}>{busy && <Loader2 className="h-4 w-4 animate-spin" />} Turn on</Button>}
      </CardHeader>
      <CardContent className="grid gap-3 text-sm">
        {error && <p role="alert" className="text-destructive">{error}</p>}
        {d && !d.total && <p className="text-muted-foreground">Nobody has opted out.</p>}
        {!!d?.total && (
          <ul className="divide-y divide-border">
            {d.items.map((o) => (
              <li key={o.phone} className="flex flex-wrap items-center gap-x-4 gap-y-1 py-2">
                <span className="font-medium">{o.phone}</span>
                <span className="flex-1 text-muted-foreground">{o.reason || "Added by you"}, {new Date(o.createdAt).toLocaleDateString(undefined, { dateStyle: "medium" })}</span>
                {o.removable && <Button size="sm" variant="ghost" disabled={busy} onClick={() => allow(o.phone)}>Allow again</Button>}
              </li>
            ))}
          </ul>
        )}
        {!!d && d.total > d.items.length && <p className="text-muted-foreground">Showing the latest {d.items.length} of {d.total.toLocaleString()}.</p>}
      </CardContent>
    </Card>
  );
}
