// Small building blocks shared by the portal's pages.
import { useCallback, useEffect, useState, type ReactNode, type SelectHTMLAttributes, type HTMLAttributes } from "react";
import { cn } from "@wasync/ui/utils";

export function useLoad<T>(fn: () => Promise<T>, deps: unknown[] = []) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<string | null>(null);
  const reload = useCallback(() => {
    fn().then((d) => { setData(d); setError(null); }).catch((e) => setError((e as Error).message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps);
  useEffect(reload, [reload]);
  return { data, error, reload };
}

export const PageHeader = ({ title, desc, children }: { title: string; desc?: string; children?: ReactNode }) => (
  <div className="flex flex-wrap items-end justify-between gap-3">
    <div>
      <h1 className="text-2xl font-semibold">{title}</h1>
      {desc && <p className="mt-1 text-sm text-muted-foreground">{desc}</p>}
    </div>
    <div className="flex gap-2">{children}</div>
  </div>
);

export const Table = ({ className, ...p }: HTMLAttributes<HTMLTableElement>) => (
  <div className="overflow-x-auto"><table className={cn("w-full text-sm", className)} {...p} /></div>
);
export const Th = ({ className, ...p }: HTMLAttributes<HTMLTableCellElement>) => (
  <th className={cn("border-b border-border px-3 py-2 text-left text-xs font-medium uppercase tracking-wide text-muted-foreground", className)} {...p} />
);
export const Td = ({ className, ...p }: HTMLAttributes<HTMLTableCellElement> & { colSpan?: number }) => (
  <td className={cn("border-b border-border px-3 py-2 align-middle", className)} {...p} />
);

export const Select = ({ className, ...p }: SelectHTMLAttributes<HTMLSelectElement>) => (
  <select className={cn("h-9 w-full rounded-md border border-border bg-card px-2 text-sm outline-none focus:ring-2 focus:ring-primary/40", className)} {...p} />
);

export const Notice = ({ msg }: { msg: { ok: boolean; text: string } | null }) =>
  msg ? <p className={cn("text-sm", msg.ok ? "text-primary" : "text-destructive")}>{msg.text}</p> : null;

export const ErrorText = ({ error }: { error: string | null }) =>
  error ? <p className="rounded-md bg-destructive/10 p-3 text-sm text-destructive">{error}</p> : null;

// Runs an action, reports success/failure, then reloads.
export function useAction(reload: () => void) {
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const run = async (fn: () => Promise<unknown>, ok?: string) => {
    setBusy(true);
    setMsg(null);
    try {
      await fn();
      if (ok) setMsg({ ok: true, text: ok });
      reload();
      return true;
    } catch (e) {
      setMsg({ ok: false, text: (e as Error).message });
      return false;
    } finally {
      setBusy(false);
    }
  };
  return { msg, setMsg, busy, run };
}
