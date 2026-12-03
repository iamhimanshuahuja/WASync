import { useEffect, useState } from "react";
import { KeyRound } from "lucide-react";
import { backend } from "@/lib/api";
import type { LicenseView } from "@/lib/types";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input, Label } from "@/components/ui/input";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";

// Activation with a one-time code issued in the WASync superadmin portal.
export function LicenseCard() {
  const [lic, setLic] = useState<LicenseView | null>(null);
  const [cloudUrl, setCloudUrl] = useState("");
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);

  useEffect(() => {
    backend.license?.().then((l) => { setLic(l); setCloudUrl(l.cloudUrl); }).catch(() => {});
  }, []);
  if (!lic) return null;

  const activate = async () => {
    setBusy(true);
    setMsg(null);
    try {
      const l = await backend.activateLicense!(cloudUrl.trim(), code.trim());
      setLic(l);
      setCode("");
      setMsg({ ok: true, text: l.workspaceName ? `Activated for ${l.workspaceName}.` : "Activated." });
    } catch (e) {
      setMsg({ ok: false, text: (e as Error).message });
    } finally {
      setBusy(false);
    }
  };

  const deactivate = async () => {
    if (!confirm("Remove the license from this computer? Sending pauses until you activate again.")) return;
    setLic(await backend.deactivateLicense!());
    setMsg({ ok: true, text: "License removed from this computer." });
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <KeyRound className="h-4 w-4" /> License
          {lic.activated ? <Badge tone="success">activated</Badge> : lic.edition === "cloud" ? <Badge tone="warning">not activated</Badge> : <Badge>community</Badge>}
        </CardTitle>
        <CardDescription>
          Enter the activation code from your WASync account. The device token is kept in your operating system's credential store.
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3 sm:max-w-md">
        <div className="grid gap-1.5">
          <Label htmlFor="cloudUrl">License server URL</Label>
          <Input id="cloudUrl" value={cloudUrl} onChange={(e) => setCloudUrl(e.target.value)} placeholder="https://<project>.supabase.co/functions/v1" />
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="code">Activation code</Label>
          <div className="flex gap-2">
            <Input id="code" value={code} onChange={(e) => setCode(e.target.value)} placeholder="XXXXX-XXXXX-XXXXX" autoComplete="off" spellCheck={false} />
            <Button onClick={activate} disabled={busy || !code.trim() || !cloudUrl.trim()}>{busy ? "Activating…" : "Activate"}</Button>
          </div>
        </div>
        {lic.activated && (
          <div><Button variant="outline" size="sm" onClick={deactivate}>Remove license from this computer</Button></div>
        )}
        {msg && <p className={msg.ok ? "text-sm text-primary" : "text-sm text-destructive"}>{msg.text}</p>}
      </CardContent>
    </Card>
  );
}
