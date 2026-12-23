// API access (web app only): tokens, a step-by-step guide and Swagger docs.
import { lazy, Suspense, useState } from "react";
import { BookOpen, KeyRound, ListChecks, Loader2 } from "lucide-react";
import { navigate, usePath } from "@/lib/router";
import { cn } from "@wasync/ui/utils";
import { Guide } from "./Guide";
import { Tokens } from "./Tokens";

const SwaggerDocs = lazy(() => import("./SwaggerDocs"));

const TABS = [
  { path: "/developers", label: "Tokens", icon: KeyRound },
  { path: "/developers/guide", label: "How to use", icon: ListChecks },
  { path: "/developers/docs", label: "Swagger docs", icon: BookOpen },
];

export default function DevelopersPage() {
  const path = usePath();
  // A token just created, so the guide and Swagger can use it. Kept in memory
  // only: it is gone when this page is left or reloaded.
  const [secret, setSecret] = useState("");
  return (
    <div className="flex flex-col gap-6">
      <div>
        <h1 className="text-2xl font-semibold">API</h1>
        <p className="text-sm text-muted-foreground">Send messages and run campaigns from your own website, CRM or billing software.</p>
      </div>
      <nav className="flex gap-1 overflow-x-auto border-b border-border" aria-label="API pages">
        {TABS.map((t) => (
          <a key={t.path} href={t.path} aria-current={path === t.path ? "page" : undefined}
            onClick={(e) => { e.preventDefault(); navigate(t.path); }}
            className={cn("-mb-px flex items-center gap-2 whitespace-nowrap border-b-2 px-3 py-2 text-sm",
              path === t.path ? "border-primary font-medium" : "border-transparent text-muted-foreground hover:text-foreground")}>
            <t.icon className="h-4 w-4" /> {t.label}
          </a>
        ))}
      </nav>
      {path === "/developers/guide" ? <Guide secret={secret} />
        : path === "/developers/docs" ? (
          <Suspense fallback={<Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />}><SwaggerDocs secret={secret} /></Suspense>
        ) : <Tokens secret={secret} setSecret={setSecret} />}
    </div>
  );
}
