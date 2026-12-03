import { useEffect, useState } from "react";
import { KeyRound, RefreshCw } from "lucide-react";
import { backend } from "@/lib/api";
import { needsActivation, type LicenseView } from "@/lib/types";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { PlanDetails } from "@/components/PlanDetails";
import { ActivationDialog } from "@/components/ActivationDialog";

export function LicenseCard() {
  const [lic, setLic] = useState<LicenseView | null>(null);
  const [dialog, setDialog] = useState(false);
  const [busy, setBusy] = useState(false);

  useEffect(() => { backend.license?.(true).then(setLic).catch(() => {}); }, []);
  if (!lic) return null;

  const refresh = async () => { setBusy(true); try { setLic(await backend.license!(true)); } finally { setBusy(false); } };
  const deactivate = async () => {
    if (!confirm("Remove the license from this computer? Creating and sending campaigns stops until you activate again.")) return;
    setLic(await backend.deactivateLicense!());
  };
  const status = lic.edition === "community" ? <Badge>community</Badge>
    : lic.revoked ? <Badge tone="danger">revoked</Badge>
    : lic.activated ? <Badge tone="success">activated</Badge> : <Badge tone="warning">not activated</Badge>;

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2"><KeyRound className="h-4 w-4" /> License {status}</CardTitle>
        <CardDescription>
          {lic.checkedAt ? `Checked ${new Date(lic.checkedAt).toLocaleString()}.` : "Your plan comes from your WASync administrator."}
          {lic.syncError && <span className="block text-warning">Could not reach the license server; showing the last known details.</span>}
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3 sm:max-w-lg">
        {lic.activated && !lic.revoked && <PlanDetails lic={lic} />}
        <div className="flex flex-wrap gap-2">
          {needsActivation(lic) || lic.edition === "community"
            ? <Button onClick={() => setDialog(true)}>Enter license key</Button>
            : <Button variant="outline" size="sm" onClick={refresh} disabled={busy}><RefreshCw className="h-3 w-3" /> Refresh</Button>}
          {lic.activated && <Button variant="outline" size="sm" onClick={deactivate}>Remove license from this computer</Button>}
        </div>
      </CardContent>
      {dialog && <ActivationDialog lic={lic} onDone={(l) => { setLic(l); setDialog(false); }} onLater={() => setDialog(false)} />}
    </Card>
  );
}
