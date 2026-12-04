import { useEffect, useState } from "react";
import type { Session } from "@supabase/supabase-js";
import { LayoutDashboard, Users, Building2, Package, ScrollText, LogOut, Download } from "lucide-react";
import { Badge } from "@wasync/ui/badge";
import { Button } from "@wasync/ui/button";
import { cn } from "@wasync/ui/utils";
import { supabase, configured } from "@/lib/supabase";
import { call, AdminError } from "@/lib/api";
import { navigate, usePath } from "@/lib/router";
import { LoginPage } from "@/pages/Login";
import { OverviewPage } from "@/pages/Overview";
import { UsersPage } from "@/pages/Users";
import { WorkspacesPage } from "@/pages/Workspaces";
import { WorkspacePage } from "@/pages/Workspace";
import { PlansPage } from "@/pages/Plans";
import { AuditPage } from "@/pages/Audit";
import { DownloadsPage } from "@/pages/Downloads";

const nav = [
  { path: "/", label: "Overview", icon: LayoutDashboard },
  { path: "/users", label: "Users", icon: Users },
  { path: "/workspaces", label: "Workspaces & licenses", icon: Building2 },
  { path: "/plans", label: "Plans", icon: Package },
  { path: "/downloads", label: "Downloads", icon: Download },
  { path: "/audit", label: "Audit log", icon: ScrollText },
];

export function App() {
  const path = usePath();
  const [session, setSession] = useState<Session | null | undefined>(undefined);
  const [denied, setDenied] = useState<string | null>(null);
  const [checked, setChecked] = useState(false);

  useEffect(() => {
    supabase.auth.getSession().then(({ data }) => setSession(data.session));
    const { data } = supabase.auth.onAuthStateChange((_e, s) => setSession(s));
    return () => data.subscription.unsubscribe();
  }, []);

  // Confirm the signed-in user is a superadmin before showing anything.
  useEffect(() => {
    setChecked(false);
    setDenied(null);
    if (!session) return;
    call("me").then(() => setChecked(true)).catch((e) => {
      setDenied(e instanceof AdminError && e.status === 403 ? "This account is not a WASync superadmin." : (e as Error).message);
    });
  }, [session?.user.id]); // eslint-disable-line react-hooks/exhaustive-deps

  if (!configured) {
    return <Centered><p>Set VITE_SUPABASE_URL and VITE_SUPABASE_ANON_KEY (run <code>scripts/dev-supabase.sh</code> for local development).</p></Centered>;
  }
  if (session === undefined) return <Centered><p className="text-muted-foreground">Loading…</p></Centered>;
  if (!session) return <LoginPage />;
  if (denied) {
    return (
      <Centered>
        <p className="text-destructive">{denied}</p>
        <Button className="mt-4" variant="outline" onClick={() => supabase.auth.signOut()}>Sign out</Button>
      </Centered>
    );
  }
  if (!checked) return <Centered><p className="text-muted-foreground">Checking access…</p></Centered>;

  const wsMatch = path.match(/^\/workspaces\/([0-9a-f-]{36})$/);
  const page =
    wsMatch ? <WorkspacePage id={wsMatch[1]} /> :
    path === "/users" ? <UsersPage /> :
    path === "/workspaces" ? <WorkspacesPage /> :
    path === "/plans" ? <PlansPage /> :
    path === "/audit" ? <AuditPage /> :
    path === "/downloads" ? <DownloadsPage /> :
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
            const active = n.path === "/" ? path === "/" : path.startsWith(n.path);
            return (
              <a key={n.path} href={n.path} onClick={(e) => { e.preventDefault(); navigate(n.path); }}
                className={cn("flex items-center gap-2 rounded-md px-2 py-1.5 text-sm hover:bg-muted", active && "bg-muted font-medium")}>
                <n.icon className="h-4 w-4" /> {n.label}
              </a>
            );
          })}
        </nav>
        <div className="mt-auto border-t border-border pt-3">
          <p className="truncate px-2 text-xs text-muted-foreground" title={session.user.email}>{session.user.email}</p>
          <Button variant="ghost" size="sm" className="mt-1 w-full justify-start" onClick={() => supabase.auth.signOut()}>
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

const Centered = ({ children }: { children: React.ReactNode }) => (
  <div className="grid min-h-screen place-items-center p-6"><div className="max-w-md text-center">{children}</div></div>
);
