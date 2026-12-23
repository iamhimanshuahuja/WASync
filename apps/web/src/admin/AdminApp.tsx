// Admin area of the web app, at /admin. Only superadmins see it; the `admin`
// edge function checks the role again on every call. Cloud target only and
// loaded lazily, so the desktop bundle never contains it.
import { useEffect, useState } from "react";
import { ArrowLeft, Building2, Download, KeyRound, LayoutDashboard, LogOut, Package, ScrollText, Users } from "lucide-react";
import { Badge } from "@wasync/ui/badge";
import { Button } from "@wasync/ui/button";
import { cn } from "@wasync/ui/utils";
import { navigate, usePath } from "@/lib/router";
import { OverviewPage } from "@/admin/pages/Overview";
import { UsersPage } from "@/admin/pages/Users";
import { WorkspacesPage } from "@/admin/pages/Workspaces";
import { WorkspacePage } from "@/admin/pages/Workspace";
import { PlansPage } from "@/admin/pages/Plans";
import { call, type ApiUse } from "@/admin/api";
import { ApiUsagePage } from "@/admin/pages/ApiUsage";
import { AuditPage } from "@/admin/pages/Audit";
import { DownloadsPage } from "@/admin/pages/Downloads";

const nav = [
  { path: "/admin", label: "Overview", icon: LayoutDashboard },
  { path: "/admin/users", label: "Users", icon: Users },
  { path: "/admin/workspaces", label: "Workspaces & licenses", icon: Building2 },
  { path: "/admin/api", label: "API usage", icon: KeyRound },
  { path: "/admin/plans", label: "Plans", icon: Package },
  { path: "/admin/downloads", label: "Downloads", icon: Download },
  { path: "/admin/audit", label: "Audit log", icon: ScrollText },
];

export default function AdminApp({ email, hasWorkspace, signOut }: { email: string; hasWorkspace: boolean; signOut: () => void }) {
  const path = usePath().replace(/\/+$/, "") || "/admin";
  const wsMatch = path.match(/^\/admin\/workspaces\/([0-9a-f-]{36})$/);
  // Customers whose API use needs a look, shown next to the menu item.
  const [alerts, setAlerts] = useState(0);
  useEffect(() => {
    const load = () => call<ApiUse[]>("api_usage").then((l) => setAlerts(l.filter((u) => u.alerts.length > 0).length)).catch(() => {});
    load();
    const t = setInterval(load, 5 * 60_000);
    return () => clearInterval(t);
  }, []);
  const page =
    wsMatch ? <WorkspacePage id={wsMatch[1]} /> :
    path === "/admin/users" ? <UsersPage /> :
    path === "/admin/workspaces" ? <WorkspacesPage /> :
    path === "/admin/api" ? <ApiUsagePage /> :
    path === "/admin/plans" ? <PlansPage /> :
    path === "/admin/audit" ? <AuditPage /> :
    path === "/admin/downloads" ? <DownloadsPage /> :
    <OverviewPage />;

  return (
    <div className="flex min-h-screen">
      <aside className="hidden w-60 shrink-0 flex-col border-r border-border bg-card p-4 md:flex">
        <div className="mb-6 flex items-center gap-2 px-2">
          <img src="/favicon.png" alt="" className="h-6 w-6" />
          <span className="font-semibold">WASync</span>
          <Badge className="ml-auto" tone="warning">admin</Badge>
        </div>
        <nav className="flex flex-col gap-1">
          {nav.map((n) => {
            const active = n.path === "/admin" ? path === "/admin" : path.startsWith(n.path);
            return (
              <a key={n.path} href={n.path} onClick={(e) => { e.preventDefault(); navigate(n.path); }}
                className={cn("flex items-center gap-2 rounded-md px-2 py-1.5 text-sm hover:bg-muted", active && "bg-muted font-medium")}>
                <n.icon className="h-4 w-4" /> {n.label}
                {n.path === "/admin/api" && alerts > 0 && <Badge tone="warning" className="ml-auto" title="Customers to look at">{alerts}</Badge>}
              </a>
            );
          })}
        </nav>
        <div className="mt-auto grid gap-1 border-t border-border pt-3">
          {hasWorkspace && (
            <Button variant="ghost" size="sm" className="justify-start" onClick={() => navigate("/")}>
              <ArrowLeft className="h-4 w-4" /> Back to my campaigns
            </Button>
          )}
          <p className="truncate px-2 text-xs text-muted-foreground" title={email}>{email}</p>
          <Button variant="ghost" size="sm" className="justify-start" onClick={signOut}>
            <LogOut className="h-4 w-4" /> Sign out
          </Button>
        </div>
      </aside>
      <main className="min-w-0 flex-1">
        <div className="mx-auto max-w-6xl p-6">{page}</div>
      </main>
    </div>
  );
}
