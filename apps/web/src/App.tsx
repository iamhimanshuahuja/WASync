import { lazy, Suspense, useEffect, useState } from "react";
import { LayoutDashboard, Megaphone, ListOrdered, Settings, Info, Pause, Play, MessageCircle, ShieldCheck, Loader2, KeyRound } from "lucide-react";
import { backend, ApiError } from "@/lib/api";
import { navigate, usePath } from "@/lib/router";
import { needsActivation, type LicenseView, type WorkerStatus } from "@/lib/types";
import { ActivationDialog } from "@/components/ActivationDialog";
import { stateLabel, stateTone } from "@/lib/status";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { DashboardPage } from "@/pages/Dashboard";
import { CampaignsPage } from "@/pages/Campaigns";
import { CampaignDetailPage } from "@/pages/CampaignDetail";
import { QueuePage } from "@/pages/Queue";
import { SettingsPage } from "@/pages/Settings";
import { AboutPage } from "@/pages/About";
import { ExitPage } from "@/pages/Exit";
import { WhatsAppPage } from "@/pages/WhatsApp";
import { CloudGate, WorkspaceMenu, type CloudContext } from "@/components/CloudGate";

const nav = [
  { path: "/", label: "Dashboard", icon: LayoutDashboard },
  { path: "/campaigns", label: "Campaigns", icon: Megaphone },
  { path: "/queue", label: "Queue", icon: ListOrdered },
  { path: "/whatsapp", label: "WhatsApp", icon: MessageCircle },
  { path: "/developers", label: "API", icon: KeyRound, cloudOnly: true },
  { path: "/settings", label: "Server settings", icon: Settings, localOnly: true },
  { path: "/about", label: "About", icon: Info },
];

// The admin area exists only in the web app, for superadmins. Lazy, so the
// desktop build (where this branch is dead code) never includes it.
const AdminApp = __WASYNC_TARGET__ === "cloud" ? lazy(() => import("@/admin/AdminApp")) : null;
// API tokens and docs: web app only, lazy because Swagger UI is large.
const DevelopersPage = __WASYNC_TARGET__ === "cloud" ? lazy(() => import("@/developers/Developers")) : null;

type WorkspaceContext = CloudContext & { workspace: NonNullable<CloudContext["workspace"]> };

export function App() {
  return __WASYNC_TARGET__ === "cloud" ? <CloudGate>{(c) => <CloudApp c={c} />}</CloudGate> : <Main />;
}

// One web app for everyone: customers get their campaigns; superadmins also
// get /admin (and only /admin when they have no workspace of their own).
function CloudApp({ c }: { c: CloudContext }) {
  const path = usePath();
  if (c.superadmin && AdminApp && (!c.workspace || path === "/admin" || path.startsWith("/admin/"))) {
    return (
      <Suspense fallback={<div className="grid min-h-screen place-items-center text-muted-foreground"><Loader2 className="h-6 w-6 animate-spin" /></div>}>
        <AdminApp email={c.email} hasWorkspace={!!c.workspace} signOut={c.signOut} />
      </Suspense>
    );
  }
  if (!c.workspace) return null; // CloudGate only allows this for superadmins
  if (path === "/admin" || path.startsWith("/admin/")) history.replaceState(null, "", "/");
  return <Main cloud={c as WorkspaceContext} />;
}

function Main({ cloud }: { cloud?: WorkspaceContext }) {
  const path = usePath();
  const [worker, setWorker] = useState<WorkerStatus | null>(null);
  const [authError, setAuthError] = useState<string | null>(null);
  const [disconnected, setDisconnected] = useState(false);
  const [lic, setLic] = useState<LicenseView | null>(null);
  const [askKey, setAskKey] = useState(false);

  useEffect(() => {
    backend.status().then((s) => setWorker(s.worker)).catch((e) => {
      if (e instanceof ApiError && e.status === 401) setAuthError(e.message);
    });
    backend.license?.(true).then((l) => { setLic(l); setAskKey(needsActivation(l)); }).catch(() => {});
    return backend.subscribe(
      (s) => { setWorker(s); setDisconnected(false); },
      () => setDisconnected(true),
    );
  }, []);

  if (authError) {
    return (
      <div className="grid min-h-screen place-items-center p-6">
        <div className="max-w-md text-center">
          <h1 className="text-xl font-semibold">WASync</h1>
          <p className="mt-2 text-muted-foreground">{authError}</p>
        </div>
      </div>
    );
  }

  const page =
    path === "/campaigns" ? <CampaignsPage worker={worker} /> :
    path.startsWith("/campaigns/") ? <CampaignDetailPage id={Number(path.split("/")[2])} worker={worker} /> :
    path === "/queue" ? <QueuePage worker={worker} /> :
    path === "/settings" ? <SettingsPage /> :
    path === "/about" ? <AboutPage /> :
    path === "/whatsapp" ? <WhatsAppPage /> :
    DevelopersPage && (path === "/developers" || path.startsWith("/developers/")) ? (
      <Suspense fallback={<Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />}><DevelopersPage /></Suspense>
    ) :
    path === "/exit" ? <ExitPage /> :
    <DashboardPage worker={worker} />;

  return (
    <div className="flex min-h-screen">
      <aside className="hidden w-56 shrink-0 border-r border-border bg-card p-4 md:block">
        <div className="mb-6 flex items-center gap-2 px-2">
          <img src="/favicon.png" alt="" className="h-6 w-6" />
          <span className="font-semibold">WASync</span>
          <Badge className="ml-auto">{backend.target}</Badge>
        </div>
        <nav className="flex flex-col gap-1">
          {nav.filter((n) => (!n.localOnly || backend.target === "local") && (!n.cloudOnly || backend.target === "cloud")).map((n) => (
            <a
              key={n.path}
              href={n.path}
              onClick={(e) => { e.preventDefault(); navigate(n.path); }}
              className={cn("flex items-center gap-2 rounded-md px-2 py-1.5 text-sm hover:bg-muted", (n.path === "/" ? path === "/" : path === n.path || path.startsWith(n.path + "/")) && "bg-muted font-medium")}
            >
              <n.icon className="h-4 w-4" /> {n.label}
            </a>
          ))}
          {cloud?.superadmin && (
            <a href="/admin" onClick={(e) => { e.preventDefault(); navigate("/admin"); }}
              className="mt-2 flex items-center gap-2 rounded-md border border-border px-2 py-1.5 text-sm hover:bg-muted">
              <ShieldCheck className="h-4 w-4 text-primary" /> Admin
            </a>
          )}
        </nav>
        {cloud && <WorkspaceMenu ctx={cloud} />}
      </aside>
      <main className="min-w-0 flex-1">
        <header className="flex flex-wrap items-center gap-3 border-b border-border bg-card px-6 py-3">
          {worker && <Badge tone={stateTone(worker.state)}>{stateLabel[worker.state]}</Badge>}
          {worker?.detail && <span className="text-sm text-muted-foreground">{worker.detail}</span>}
          {worker?.state === "waha_disconnected" && path !== "/whatsapp" && (
            <Button size="sm" onClick={() => navigate("/whatsapp")}><MessageCircle className="h-4 w-4" /> Connect WhatsApp</Button>
          )}
          {disconnected && <Badge tone="warning">{cloud ? "Reconnecting…" : "Reconnecting to local app…"}</Badge>}
          {lic && needsActivation(lic) && !askKey && (
            <Button size="sm" variant="outline" onClick={() => setAskKey(true)}>Not activated · Enter license key</Button>
          )}
          <div className="ml-auto flex gap-2">
            {worker?.state === "paused" ? (
              <Button size="sm" onClick={() => backend.resumeAll()}><Play className="h-4 w-4" /> Resume campaigns</Button>
            ) : (
              <Button size="sm" variant="outline" onClick={() => backend.pauseAll()}><Pause className="h-4 w-4" /> Pause all</Button>
            )}
          </div>
        </header>
        <div className="mx-auto max-w-5xl p-6">
          {cloud && !cloud.workspace.wahaConnected && (
            <p className="mb-4 rounded-md border border-warning/40 bg-warning/10 px-3 py-2 text-sm">WhatsApp isn't connected for {cloud.workspace.name} yet. Your WASync administrator sets it up; until then messages wait in the queue.</p>
          )}
          {cloud && (!cloud.workspace.license || cloud.workspace.license.status !== "active") && (
            <p className="mb-4 rounded-md border border-destructive/40 bg-destructive/5 px-3 py-2 text-sm">This workspace has no active license, so nothing will be sent. Contact your WASync administrator.</p>
          )}
          {page}
        </div>
      </main>
      {lic && askKey && (
        <ActivationDialog lic={lic} onLater={() => setAskKey(false)}
          onDone={(l) => { setLic(l); setAskKey(false); location.reload(); }} />
      )}
    </div>
  );
}
