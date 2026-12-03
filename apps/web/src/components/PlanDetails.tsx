import type { LicenseView } from "@/lib/types";
import { Badge } from "@/components/ui/badge";

const fmt = (s: string) => new Date(s).toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" });

export function PlanDetails({ lic }: { lic: LicenseView }) {
  const l = lic.license;
  const pct = l && l.quota > 0 ? Math.min(100, (l.used / l.quota) * 100) : 0;
  return (
    <div className="grid gap-1 text-sm">
      <Row k="Workspace" v={lic.workspaceName || "–"} />
      {l ? (
        <>
          <Row k="Plan" v={<span className="flex items-center gap-2">{l.planName}<Badge tone={l.status === "active" ? "success" : "danger"}>{l.status}</Badge></span>} />
          <Row k="Messages this period" v={`${l.used.toLocaleString()} of ${l.quota.toLocaleString()}`} />
          <div className="h-1.5 overflow-hidden rounded-full bg-muted"><div className={pct >= 100 ? "h-full bg-destructive" : "h-full bg-primary"} style={{ width: `${pct}%` }} /></div>
          <Row k="Current period" v={`${fmt(l.periodStart)} – ${fmt(l.periodEnd)}`} />
          <Row k="License valid until" v={fmt(l.expiresAt)} />
          <Row k="Computers allowed" v={String(l.maxDevices)} />
        </>
      ) : (
        <Row k="Plan" v={<Badge tone="danger">no active license</Badge>} />
      )}
      <Row k="WhatsApp (WAHA) connection" v={lic.wahaManaged ? "Set up by your administrator" : "Not provided, set it in Server settings"} />
    </div>
  );
}

const Row = ({ k, v }: { k: string; v: React.ReactNode }) => (
  <div className="flex justify-between gap-4 border-b border-border py-1.5"><span className="text-muted-foreground">{k}</span><span className="text-right">{v}</span></div>
);
