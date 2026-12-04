// Web app only: sign-in, password reset and workspace choice before the app.
import { useEffect, useState, type ReactNode } from "react";
import { Building2, Download, Loader2, LogOut } from "lucide-react";
import * as cloud from "@/lib/cloud";
import { backend } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { Input, Label } from "@/components/ui/input";

function Shell({ title, sub, children }: { title: string; sub?: string; children: ReactNode }) {
  return (
    <div className="grid min-h-screen place-items-center bg-muted/40 p-6">
      <div className="w-full max-w-sm rounded-xl border border-border bg-card p-6 shadow-sm">
        <div className="mb-5 flex items-center gap-2">
          <img src="/favicon.png" alt="" className="h-7 w-7" />
          <span className="text-lg font-semibold">WASync</span>
        </div>
        <h1 className="text-xl font-semibold">{title}</h1>
        {sub && <p className="mt-1 text-sm text-muted-foreground">{sub}</p>}
        <div className="mt-5">{children}</div>
      </div>
    </div>
  );
}

function SignIn() {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ error?: string; info?: string }>({});
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setMsg({});
    try {
      await cloud.signIn(email.trim(), password);
    } catch (err) {
      setMsg({ error: err instanceof Error ? err.message : String(err) });
    } finally {
      setBusy(false);
    }
  };
  const forgot = async () => {
    if (!email.trim()) return setMsg({ error: "Type your email first, then press Forgot password." });
    try {
      await cloud.sendPasswordReset(email.trim());
      setMsg({ info: "If this email has an account, a reset link is on its way." });
    } catch (err) {
      setMsg({ error: err instanceof Error ? err.message : String(err) });
    }
  };
  return (
    <Shell title="Sign in" sub="Run your WhatsApp campaigns from the cloud, even when your computer is off.">
      <form className="grid gap-3" onSubmit={submit}>
        <div className="grid gap-1.5"><Label htmlFor="em">Email</Label><Input id="em" type="email" autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} required /></div>
        <div className="grid gap-1.5"><Label htmlFor="pw">Password</Label><Input id="pw" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} required /></div>
        {msg.error && <p className="text-sm text-destructive">{msg.error}</p>}
        {msg.info && <p className="text-sm text-primary">{msg.info}</p>}
        <Button type="submit" disabled={busy}>{busy && <Loader2 className="h-4 w-4 animate-spin" />} Sign in</Button>
        <button type="button" className="text-sm text-muted-foreground underline" onClick={forgot}>Forgot password?</button>
      </form>
      <p className="mt-4 text-xs text-muted-foreground">No account? Your WASync administrator creates one for you.</p>
    </Shell>
  );
}

function NewPassword({ onDone }: { onDone: () => void }) {
  const [pw, setPw] = useState("");
  const [error, setError] = useState("");
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      await cloud.setPassword(pw);
      onDone();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };
  return (
    <Shell title="Choose a new password">
      <form className="grid gap-3" onSubmit={submit}>
        <div className="grid gap-1.5"><Label htmlFor="npw">New password</Label><Input id="npw" type="password" minLength={8} autoComplete="new-password" value={pw} onChange={(e) => setPw(e.target.value)} required /></div>
        {error && <p className="text-sm text-destructive">{error}</p>}
        <Button type="submit">Save password</Button>
      </form>
    </Shell>
  );
}

export interface CloudContext {
  email: string;
  /** WASync operator: also sees the admin area (/admin). */
  superadmin: boolean;
  workspaces: cloud.CloudWorkspace[];
  /** null only for a superadmin with no web-app workspace of their own. */
  workspace: cloud.CloudWorkspace | null;
  switchTo: (id: string) => void;
  signOut: () => void;
}

export function CloudGate({ children }: { children: (c: CloudContext) => ReactNode }) {
  const [recovery, setRecovery] = useState(() => cloud.takeSessionFromUrl() === "recovery");
  const [signedIn, setSignedIn] = useState(() => !!cloud.currentSession());
  const [data, setData] = useState<Awaited<ReturnType<typeof cloud.me>> | null>(null);
  const [ready, setReady] = useState("");
  const [error, setError] = useState("");

  useEffect(() => cloud.onAuthChange(() => setSignedIn(!!cloud.currentSession())), []);
  useEffect(() => {
    if (!signedIn || recovery) return;
    setError("");
    cloud.me().then((d) => {
      setData(d);
      const ids = d.workspaces.filter((w) => w.webApp).map((w) => w.id);
      if (!ids.length) { if (d.superadmin) setReady("none"); return; }
      const pick = ids.includes(cloud.currentWorkspace()) ? cloud.currentWorkspace() : ids[0];
      cloud.chooseWorkspace(pick);
      // Load the status once before rendering so image links have their token.
      backend.status().catch(() => {}).finally(() => setReady(pick));
    }).catch((e) => setError(e instanceof Error ? e.message : String(e)));
  }, [signedIn, recovery]);

  if (recovery && signedIn) return <NewPassword onDone={() => setRecovery(false)} />;
  if (!signedIn) return <SignIn />;
  if (error) {
    return (
      <Shell title="Can't open WASync" sub={error}>
        <div className="flex gap-2"><Button onClick={() => location.reload()}>Try again</Button><Button variant="outline" onClick={() => cloud.signOut()}>Sign out</Button></div>
      </Shell>
    );
  }
  if (data && !data.superadmin && data.workspaces.length && !data.workspaces.some((w) => w.webApp)) {
    return <DesktopOnly email={data.user.email} names={data.workspaces.map((w) => w.name)} />;
  }
  if (!data || ((data.workspaces.length || data.superadmin) && !ready)) {
    return <div className="grid min-h-screen place-items-center text-muted-foreground"><Loader2 className="h-6 w-6 animate-spin" /></div>;
  }
  if (!data.workspaces.length && !data.superadmin) {
    return (
      <Shell title="No workspace yet" sub={`${data.user.email} isn't part of a WASync workspace. Ask your WASync administrator to add you.`}>
        <Button variant="outline" onClick={() => cloud.signOut()}><LogOut className="h-4 w-4" /> Sign out</Button>
      </Shell>
    );
  }
  const usable = data.workspaces.filter((w) => w.webApp);
  const workspace = usable.find((w) => w.id === ready) ?? usable[0] ?? null;
  return children({
    email: data.user.email,
    superadmin: !!data.superadmin,
    workspaces: usable,
    workspace,
    switchTo: (id) => { cloud.chooseWorkspace(id); location.assign("/"); },
    signOut: () => { cloud.signOut(); },
  });
}

const PLATFORM: Record<string, string> = { windows: "Windows", macos: "macOS", "macos-arm64": "macOS (Apple silicon)", "macos-amd64": "macOS (Intel)", linux: "Linux" };

// The account's plan includes the desktop app only.
function DesktopOnly({ email, names }: { email: string; names: string[] }) {
  const [builds, setBuilds] = useState<Awaited<ReturnType<typeof cloud.desktopDownloads>>>([]);
  useEffect(() => { cloud.desktopDownloads().then(setBuilds).catch(() => {}); }, []);
  return (
    <Shell title="Your plan uses the desktop app" sub={`${names.join(", ")} is on a desktop-only plan, so campaigns are sent from the WASync app on your computer. Ask your WASync administrator if you'd like the web app too.`}>
      <div className="grid gap-2">
        {builds.map((b) => (
          <a key={b.platform} href={b.download_url}><Button className="w-full"><Download className="h-4 w-4" /> Download for {PLATFORM[b.platform] ?? b.platform} (v{b.version})</Button></a>
        ))}
        <p className="text-xs text-muted-foreground">Signed in as {email}.</p>
        <Button variant="outline" onClick={() => cloud.signOut()}><LogOut className="h-4 w-4" /> Sign out</Button>
      </div>
    </Shell>
  );
}

export function WorkspaceMenu({ ctx }: { ctx: CloudContext & { workspace: cloud.CloudWorkspace } }) {
  return (
    <div className="mt-6 grid gap-2 border-t border-border pt-4 text-sm">
      {ctx.workspaces.length > 1 ? (
        <label className="grid gap-1">
          <span className="text-xs text-muted-foreground">Workspace</span>
          <select className="rounded-md border border-border bg-card px-2 py-1.5" value={ctx.workspace.id} onChange={(e) => ctx.switchTo(e.target.value)}>
            {ctx.workspaces.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}
          </select>
        </label>
      ) : (
        <div className="flex items-center gap-2 font-medium"><Building2 className="h-4 w-4 text-muted-foreground" /> {ctx.workspace.name}</div>
      )}
      {ctx.workspace.license && (
        <div className="text-xs text-muted-foreground">
          {ctx.workspace.license.planName} · {ctx.workspace.license.used}/{ctx.workspace.license.quota} messages this period
        </div>
      )}
      <div className="truncate text-xs text-muted-foreground" title={ctx.email}>{ctx.email}</div>
      <Button size="sm" variant="ghost" className="justify-start px-2" onClick={ctx.signOut}><LogOut className="h-4 w-4" /> Sign out</Button>
    </div>
  );
}
