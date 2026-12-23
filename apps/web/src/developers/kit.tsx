import { useState } from "react";
import { Check, Copy } from "lucide-react";
import { API_URL } from "@/lib/cloud";
import { Button } from "@/components/ui/button";

export const BASE_URL = `${API_URL || location.origin}/api/v1`;

export function CopyButton({ text, label = "Copy" }: { text: string; label?: string }) {
  const [state, setState] = useState<"" | "Copied" | "Press Ctrl+C">("");
  const copy = () =>
    navigator.clipboard.writeText(text).then(() => setState("Copied"), () => setState("Press Ctrl+C")).then(() => setTimeout(() => setState(""), 2000));
  return (
    <Button size="sm" variant="outline" onClick={copy}>
      {state === "Copied" ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />} {state || label}
    </Button>
  );
}

export function Code({ text }: { text: string }) {
  return (
    <div className="relative">
      <pre className="overflow-x-auto rounded-md border border-border bg-muted p-3 pr-24 text-xs leading-relaxed"><code>{text}</code></pre>
      <div className="absolute right-2 top-2"><CopyButton text={text} /></div>
    </div>
  );
}
