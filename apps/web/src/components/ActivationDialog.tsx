import { useState } from "react";
import { KeyRound, CheckCircle2 } from "lucide-react";
import { backend, ApiError } from "@/lib/api";
import type { LicenseView } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Input, Label } from "@/components/ui/input";
import { PlanDetails } from "@/components/PlanDetails";

// Shown when this computer needs a license key from the WASync administrator.
// Campaigns can't be created or started until it is activated.
export function ActivationDialog({ lic, onDone, onLater }: { lic: LicenseView; onDone: (l: LicenseView) => void; onLater: () => void }) {
  const [key, setKey] = useState("");
  const [server, setServer] = useState(lic.cloudUrl);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState<LicenseView | null>(null);

  const activate = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      setDone(await backend.activateLicense!(key.trim(), server.trim()));
    } catch (err) {
      setError(err instanceof ApiError ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 grid place-items-center bg-black/50 p-4 backdrop-blur-sm" role="dialog" aria-modal="true" aria-labelledby="act-title">
      <div className="w-full max-w-lg rounded-xl border border-border bg-card p-6 shadow-xl">
        {done ? (
          <div className="grid gap-4">
            <div className="flex items-center gap-2">
              <CheckCircle2 className="h-6 w-6 text-primary" />
              <h2 id="act-title" className="text-lg font-semibold">WASync is activated</h2>
            </div>
            <PlanDetails lic={done} />
            <Button onClick={() => onDone(done)}>Start using WASync</Button>
          </div>
        ) : (
          <form className="grid gap-4" onSubmit={activate}>
            <div className="flex items-center gap-2">
              <KeyRound className="h-5 w-5 text-primary" />
              <h2 id="act-title" className="text-lg font-semibold">{lic.revoked ? "License no longer valid" : "Activate WASync"}</h2>
            </div>
            <p className="text-sm text-muted-foreground">
              {lic.revoked
                ? "This computer's license was revoked or moved. Enter a new license key from your WASync administrator."
                : "Enter the license key you received from your WASync administrator. It unlocks your plan and sets up your WhatsApp (WAHA) connection."}
            </p>
            <div className="grid gap-1.5">
              <Label htmlFor="license-key">License key</Label>
              <Input id="license-key" autoFocus value={key} onChange={(e) => setKey(e.target.value)} placeholder="WASYNC-XXXXX-XXXXX-XXXXX-XXXXX-XXXXX"
                className="font-mono" autoComplete="off" spellCheck={false} />
            </div>
            {!lic.cloudUrl && (
              <div className="grid gap-1.5">
                <Label htmlFor="license-server">License server</Label>
                <Input id="license-server" value={server} onChange={(e) => setServer(e.target.value)} placeholder="https://<project>.supabase.co/functions/v1" />
              </div>
            )}
            {error && <p className="rounded-md bg-destructive/10 p-2 text-sm text-destructive">{error}</p>}
            <div className="flex items-center justify-between gap-2">
              <button type="button" className="text-sm text-muted-foreground underline-offset-2 hover:underline" onClick={onLater}>Later</button>
              <Button type="submit" disabled={busy || !key.trim() || !server.trim()}>{busy ? "Verifying…" : "Activate"}</Button>
            </div>
          </form>
        )}
      </div>
    </div>
  );
}
