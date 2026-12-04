// Visual building blocks shared by the campaign list and detail pages.
import { Ban, Check, CheckCheck, Clock, FileText, HelpCircle, Loader2, MinusCircle, XCircle } from "lucide-react";
import type { Campaign, RecipientStatus } from "@/lib/types";
import { backend } from "@/lib/api";
import { cn } from "@wasync/ui/utils";

export function totals(c: Campaign) {
  const k = c.counts;
  const total = k.pending + k.sent + k.failed + k.unknown + k.skipped + k.cancelled;
  const done = total - k.pending;
  return { total, done, pct: total ? Math.round((done / total) * 100) : 0 };
}

// Rough time left while sending: waiting messages x average delay.
export function timeLeft(c: Campaign) {
  const s = Math.round((c.counts.pending * (c.minDelayMs + c.maxDelayMs)) / 2000);
  if (!c.counts.pending) return "";
  if (s < 90) return `about ${s} s left`;
  if (s < 5400) return `about ${Math.round(s / 60)} min left`;
  return `about ${(s / 3600).toFixed(1)} h left`;
}

export const STATUS_STYLE: Record<Campaign["status"], { label: string; cls: string; dot: string }> = {
  draft: { label: "Draft", cls: "bg-muted text-foreground", dot: "bg-muted-foreground" },
  running: { label: "Sending", cls: "bg-primary/15 text-primary", dot: "bg-primary animate-pulse" },
  paused: { label: "Paused", cls: "bg-warning/20 text-foreground", dot: "bg-warning" },
  completed: { label: "Done", cls: "bg-primary/10 text-primary", dot: "bg-primary" },
  cancelled: { label: "Cancelled", cls: "bg-destructive/10 text-destructive", dot: "bg-destructive" },
};

const SCHEDULED = { label: "Scheduled", cls: "bg-card text-primary ring-1 ring-primary/40", dot: "bg-primary" };

export const isScheduled = (c: Pick<Campaign, "status" | "scheduledAt">) => c.status === "draft" && !!c.scheduledAt;

export function StatusPill({ status, scheduledAt }: { status: Campaign["status"]; scheduledAt?: number }) {
  const s = status === "draft" && scheduledAt ? SCHEDULED : STATUS_STYLE[status];
  return (
    <span className={cn("inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-medium", s.cls)}>
      <span className={cn("h-1.5 w-1.5 rounded-full", s.dot)} /> {s.label}
    </span>
  );
}

// Donut: sent (primary), failed/unknown (destructive), skipped/cancelled (muted), waiting (track).
export function ProgressRing({ c, size = 72 }: { c: Campaign; size?: number }) {
  const { total, pct } = totals(c);
  const k = c.counts;
  const r = (size - 8) / 2;
  const len = 2 * Math.PI * r;
  const seg = (n: number) => (total ? (n / total) * len : 0);
  const parts = [
    { n: seg(k.sent), cls: "stroke-primary" },
    { n: seg(k.failed + k.unknown), cls: "stroke-destructive" },
    { n: seg(k.skipped + k.cancelled), cls: "stroke-muted-foreground/40" },
  ];
  let off = 0;
  return (
    <div className="relative grid shrink-0 place-items-center" style={{ width: size, height: size }}>
      <svg width={size} height={size} className="-rotate-90">
        <circle cx={size / 2} cy={size / 2} r={r} fill="none" strokeWidth={7} className="stroke-muted" />
        {parts.map((p, i) => {
          const el = p.n > 0 && (
            <circle key={i} cx={size / 2} cy={size / 2} r={r} fill="none" strokeWidth={7} className={cn(p.cls, "transition-all duration-500")}
              strokeDasharray={`${p.n} ${len - p.n}`} strokeDashoffset={-off} />
          );
          off += p.n;
          return el;
        })}
      </svg>
      <div className="absolute text-center leading-tight">
        <div className={cn("font-semibold tabular-nums", size < 60 ? "text-[10px]" : size > 100 ? "text-xl" : "text-sm")}>{total ? `${pct}%` : "–"}</div>
      </div>
    </div>
  );
}

export function CountChips({ c }: { c: Campaign }) {
  const k = c.counts;
  const chip = (n: number, label: string, Icon: typeof Check, cls: string) =>
    n > 0 && (
      <span className={cn("inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-xs tabular-nums", cls)}>
        <Icon className="h-3 w-3" /> {n} {label}
      </span>
    );
  return (
    <div className="flex flex-wrap gap-1.5">
      {chip(k.sent, "sent", CheckCheck, "bg-primary/10 text-primary")}
      {chip(k.pending, "waiting", Clock, "bg-muted text-muted-foreground")}
      {chip(k.failed, "failed", XCircle, "bg-destructive/10 text-destructive")}
      {chip(k.unknown, "unknown", HelpCircle, "bg-warning/15 text-foreground")}
      {chip(k.skipped, "skipped", MinusCircle, "bg-muted text-muted-foreground")}
      {chip(k.cancelled, "cancelled", Ban, "bg-muted text-muted-foreground")}
    </div>
  );
}

export function Thumb({ c, size = "h-12 w-12" }: { c: Campaign; size?: string }) {
  return c.attachmentId
    ? <img src={backend.attachmentUrl(c.attachmentId)} alt="" className={cn(size, "shrink-0 rounded-md border border-border object-cover")} />
    : <div className={cn(size, "grid shrink-0 place-items-center rounded-md bg-primary/10 text-primary")}><FileText className="h-5 w-5" /></div>;
}

export const RECIPIENT_STATUS: Record<RecipientStatus, { label: string; Icon: typeof Check; cls: string }> = {
  draft: { label: "Not started", Icon: Clock, cls: "text-muted-foreground" },
  pending: { label: "Waiting", Icon: Clock, cls: "text-muted-foreground" },
  sending: { label: "Sending", Icon: Loader2, cls: "text-primary [&>svg]:animate-spin" },
  sent: { label: "Sent", Icon: CheckCheck, cls: "text-primary" },
  failed: { label: "Failed", Icon: XCircle, cls: "text-destructive" },
  unknown: { label: "Unknown", Icon: HelpCircle, cls: "text-warning" },
  skipped: { label: "Skipped", Icon: MinusCircle, cls: "text-muted-foreground" },
  cancelled: { label: "Cancelled", Icon: Ban, cls: "text-muted-foreground" },
};

// WhatsApp-like bubble. Variables are shown highlighted when not rendered.
export function Bubble({ text, imageId, highlightVars }: { text: string; imageId?: number; highlightVars?: boolean }) {
  const parts = highlightVars ? text.split(/(\{\{\s*[a-zA-Z0-9_.]+\s*\}\})/g) : [text];
  return (
    <div className="rounded-lg bg-[#efeae2] p-4 dark:bg-[#0b141a]">
      <div className="ml-auto w-fit max-w-[85%] overflow-hidden rounded-lg bg-[#d9fdd3] text-sm text-[#111b21] shadow-sm dark:bg-[#005c4b] dark:text-[#e9edef]">
        {imageId ? <img src={backend.attachmentUrl(imageId)} alt="" className="max-h-56 w-full object-cover" /> : null}
        {text.trim() ? (
          <p className="whitespace-pre-wrap px-3 py-2">
            {parts.map((p, i) => /^\{\{/.test(p) ? <mark key={i} className="rounded bg-[#25d366]/25 px-0.5 text-inherit">{p}</mark> : p)}
          </p>
        ) : !imageId && <p className="px-3 py-2 italic opacity-60">Empty message</p>}
        <div className="flex justify-end gap-1 px-2 pb-1 text-[10px] opacity-60"><CheckCheck className="h-3 w-3" /></div>
      </div>
    </div>
  );
}
