// One-time WhatsApp setup: create the workspace's own session on the WAHA
// server, show its QR code, and confirm once the phone is linked.
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { CheckCircle2, Loader2, MessageCircle, QrCode, RefreshCw, Smartphone, Unlink } from "lucide-react";
import { backend } from "@/lib/api";
import { navigate } from "@/lib/router";
import type { WhatsAppConnection, WhatsAppQR } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { cn } from "@wasync/ui/utils";

const OptOuts = __WASYNC_TARGET__ === "cloud" ? lazy(() => import("@/cloud/OptOuts")) : null;

const STEPS = ["Connect", "Scan the QR code", "Ready to send"];

function stepOf(c: WhatsAppConnection | null) {
  if (!c || !c.configured) return 0;
  if (c.status === "WORKING") return 2;
  if (c.status === "SCAN_QR_CODE" || c.status === "STARTING") return 1;
  return 0;
}

export function WhatsAppPage() {
  const [c, setC] = useState<WhatsAppConnection | null>(null);
  const [qr, setQr] = useState<WhatsAppQR | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const status = c?.status;

  const load = () => backend.whatsapp().then((x) => { setC(x); setErr(x.error ?? ""); }).catch((e) => setErr(String(e.message ?? e)));
  useEffect(() => { load(); }, []);

  // While waiting for the phone: poll the state, refresh the QR (WAHA rotates it).
  useEffect(() => {
    if (status !== "SCAN_QR_CODE" && status !== "STARTING") return;
    const t = setInterval(load, 3000);
    return () => clearInterval(t);
  }, [status]);
  const qrTimer = useRef<ReturnType<typeof setInterval>>(undefined);
  useEffect(() => {
    clearInterval(qrTimer.current);
    if (status !== "SCAN_QR_CODE") { setQr(null); return; }
    const get = () => backend.whatsappQR().then(setQr).catch(() => {});
    get();
    qrTimer.current = setInterval(get, 15000);
    return () => clearInterval(qrTimer.current);
  }, [status]);

  const act = async (f: () => Promise<WhatsAppConnection>) => {
    setBusy(true);
    setErr("");
    try {
      const x = await f();
      setC(x);
      setErr(x.error ?? "");
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const step = stepOf(c);
  return (
    <div className="flex flex-col gap-6">
      <div>
        <h1 className="text-2xl font-semibold">WhatsApp</h1>
        <p className="text-sm text-muted-foreground">Link your WhatsApp number once. Campaigns are sent from this number.</p>
      </div>

      <ol className="flex flex-wrap items-center gap-2 text-sm">
        {STEPS.map((s, i) => (
          <li key={s} className="flex items-center gap-2">
            <span className={cn("flex items-center gap-2 rounded-full px-3 py-1", i < step ? "bg-primary/10 text-primary" : i === step ? "bg-primary text-primary-foreground" : "bg-muted text-muted-foreground")}>
              <span className="tabular-nums">{i + 1}</span> {s}
            </span>
            {i < STEPS.length - 1 && <span className="h-px w-6 bg-border" />}
          </li>
        ))}
      </ol>

      {!c ? (
        <p className="text-sm text-muted-foreground"><Loader2 className="mr-2 inline h-4 w-4 animate-spin" />Checking your WhatsApp connection…</p>
      ) : !c.configured ? (
        <Card>
          <CardHeader><CardTitle>WhatsApp server not set up yet</CardTitle></CardHeader>
          <CardContent className="text-sm text-muted-foreground">{c.error || "Your WASync administrator adds the WhatsApp server to your account. After that, come back here to link your number."}</CardContent>
        </Card>
      ) : status === "WORKING" ? (
        <Card>
          <CardContent className="flex flex-wrap items-center gap-4 p-6">
            <div className="grid h-14 w-14 place-items-center rounded-full bg-primary/10 text-primary"><CheckCircle2 className="h-8 w-8" /></div>
            <div className="min-w-0 flex-1">
              <div className="text-lg font-semibold">WhatsApp is connected</div>
              <div className="text-sm text-muted-foreground">{[c.name, c.phone].filter(Boolean).join(" · ")}</div>
            </div>
            <div className="flex flex-wrap gap-2">
              <Button onClick={() => navigate("/campaigns")}><MessageCircle className="h-4 w-4" /> Start a campaign</Button>
              <Button variant="outline" disabled={busy} onClick={() => confirm("Unlink this WhatsApp number? Campaigns stop sending until you scan a new QR code.") && act(backend.logoutWhatsApp)}>
                <Unlink className="h-4 w-4" /> Unlink number
              </Button>
            </div>
          </CardContent>
        </Card>
      ) : status === "SCAN_QR_CODE" || status === "STARTING" ? (
        <Card>
          <CardHeader>
            <CardTitle>Scan this QR code with WhatsApp</CardTitle>
            <CardDescription>The code refreshes every few seconds. Keep this page open until it says connected.</CardDescription>
          </CardHeader>
          <CardContent className="flex flex-wrap items-start gap-8">
            <div className="grid h-64 w-64 shrink-0 place-items-center rounded-lg border border-border bg-white p-2">
              {qr ? <img src={`data:${qr.mimetype};base64,${qr.data}`} alt="WhatsApp QR code" className="h-full w-full" />
                : <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />}
            </div>
            <ol className="grid max-w-sm gap-3 text-sm">
              <li className="flex gap-2"><Smartphone className="mt-0.5 h-4 w-4 shrink-0 text-primary" /><span>Open WhatsApp on the phone whose number you want to send from.</span></li>
              <li className="flex gap-2"><span className="w-4 shrink-0 text-center font-semibold text-primary">⋮</span><span>Tap <b>Settings</b> (iPhone) or the <b>⋮ menu</b> (Android), then <b>Linked devices</b>.</span></li>
              <li className="flex gap-2"><QrCode className="mt-0.5 h-4 w-4 shrink-0 text-primary" /><span>Tap <b>Link a device</b> and point the phone at this code.</span></li>
              <li className="text-muted-foreground">Session <code className="rounded bg-muted px-1">{c.session}</code> · {status === "STARTING" ? "starting…" : "waiting for scan"}</li>
            </ol>
          </CardContent>
        </Card>
      ) : (
        <Card>
          <CardHeader>
            <CardTitle>Connect your WhatsApp number</CardTitle>
            <CardDescription>
              WASync creates your own WhatsApp session <code className="rounded bg-muted px-1">{c.session}</code> and shows a QR code to scan.
              {status === "FAILED" && " The last session stopped with an error; connecting again restarts it."}
            </CardDescription>
          </CardHeader>
          <CardContent>
            <Button disabled={busy} onClick={() => act(backend.connectWhatsApp)}>
              {busy ? <Loader2 className="h-4 w-4 animate-spin" /> : <QrCode className="h-4 w-4" />} Connect WhatsApp
            </Button>
          </CardContent>
        </Card>
      )}

      {OptOuts && c?.configured && c.status === "WORKING" && <Suspense fallback={null}><OptOuts /></Suspense>}

      {err && c?.configured && (
        <p className="flex items-center gap-2 text-sm text-destructive">
          {err} <Button size="sm" variant="ghost" onClick={load}><RefreshCw className="h-3 w-3" /> Check again</Button>
        </p>
      )}
    </div>
  );
}
