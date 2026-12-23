// The whole workflow as ready-to-run requests, in the reader's language.
import { useState } from "react";
import { navigate } from "@/lib/router";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { cn } from "@wasync/ui/utils";
import { BASE_URL, Code } from "./kit";

type Lang = "curl" | "Node.js" | "PHP" | "Python";
interface Call { method: "GET" | "POST"; path: string; body?: object; headers?: Record<string, string> }

function snippet(lang: Lang, c: Call, token: string): string {
  const url = BASE_URL + c.path;
  const json = c.body && JSON.stringify(c.body, null, 2);
  const headers: [string, string][] = [["Authorization", `Bearer ${token}`],
    ...(json ? [["Content-Type", "application/json"] as [string, string]] : []), ...Object.entries(c.headers ?? {})];
  switch (lang) {
    case "curl":
      return [`curl -X ${c.method} "${url}"`, ...headers.map(([k, v]) => `  -H "${k}: ${v}"`),
        ...(json ? [`  -d '${json}'`] : [])].join(" \\\n");
    case "Node.js":
      return `const res = await fetch("${url}", {\n  method: "${c.method}",\n  headers: {\n${headers.map(([k, v]) => `    "${k}": "${v}",`).join("\n")}\n  },\n${
        json ? `  body: JSON.stringify(${json.replace(/\n/g, "\n  ")}),\n` : ""}});\nconsole.log(res.status, await res.json());`;
    case "PHP":
      return `<?php\n$ch = curl_init("${url}");\ncurl_setopt_array($ch, [\n  CURLOPT_CUSTOMREQUEST => "${c.method}",\n  CURLOPT_RETURNTRANSFER => true,\n  CURLOPT_HTTPHEADER => [\n${
        headers.map(([k, v]) => `    "${k}: ${v}",`).join("\n")}\n  ],\n${json ? `  CURLOPT_POSTFIELDS => '${json}',\n` : ""}]);\necho curl_exec($ch);`;
    case "Python":
      return `import requests\n\nres = requests.${c.method.toLowerCase()}(\n    "${url}",\n    headers={\n${headers.map(([k, v]) => `        "${k}": "${v}",`).join("\n")}\n    },\n${
        json ? `    json=${json.replace(/\n/g, "\n    ")},\n` : ""})\nprint(res.status_code, res.json())`;
  }
}

const SINGLE: { title: string; text: string; call: Call }[] = [
  { title: "Check your token", text: "Shows your workspace, the quota left and whether WhatsApp is connected.", call: { method: "GET", path: "/account" } },
  {
    title: "Send a message",
    text: "The answer comes back at once with an id and status pending. The Idempotency-Key, such as your order number, makes sure a repeated request never sends twice.",
    call: { method: "POST", path: "/messages", headers: { "Idempotency-Key": "order-1001" }, body: { phone: "+919876543210", name: "Ravi", body: "Hi {{name}}, your order is ready." } },
  },
  {
    title: "Or send to several numbers at once",
    text: "Use phones instead of phone, up to 100 numbers. Everyone gets the same text, and the answer has one id per person. For more people, or a name for each, run a campaign.",
    call: { method: "POST", path: "/messages", headers: { "Idempotency-Key": "notice-1" }, body: { phones: ["+919876543210", "+919876543211"], body: "Our shop is closed tomorrow." } },
  },
  { title: "Check if it was sent", text: "Replace 1 with an id you got when sending. The status becomes sent, or failed with the reason in error.", call: { method: "GET", path: "/messages/1" } },
];

const CAMPAIGN: typeof SINGLE = [
  { title: "Create a contact list", text: "Keep the id from the answer.", call: { method: "POST", path: "/lists", body: { name: "Diwali customers" } } },
  {
    title: "Add contacts", text: "Use the list id in the address. attributes are extra values for your message text.",
    call: { method: "POST", path: "/lists/1/contacts", body: { consentSource: "website form", defaultCountryCode: "91", contacts: [{ phone: "9876543210", name: "Ravi", attributes: { due_amount: "500" } }] } },
  },
  { title: "Create the message text", text: "{{name}} and {{due_amount}} are replaced for each contact.", call: { method: "POST", path: "/templates", body: { name: "Reminder", body: "Hi {{name}}, ₹{{due_amount}} is due." } } },
  { title: "Create the campaign", text: "Put in the template and list ids. It stays a draft until you start it.", call: { method: "POST", path: "/campaigns", body: { name: "Diwali reminder", templateId: 1, listId: 1 } } },
  { title: "Start it", text: "Messages go out one by one, 8 to 20 seconds apart unless you set other delays.", call: { method: "POST", path: "/campaigns/1/start" } },
  { title: "Follow the result", text: "Counts of sent, failed and waiting messages.", call: { method: "GET", path: "/campaigns/1" } },
];

export function Guide({ secret }: { secret: string }) {
  const [lang, setLang] = useState<Lang>("curl");
  const [flow, setFlow] = useState<"single" | "campaign">("single");
  const choice = (on: boolean) => cn("rounded-md px-3 py-1.5 text-sm", on ? "bg-card font-medium shadow-sm" : "text-muted-foreground hover:text-foreground");
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap justify-between gap-3">
        <div className="flex rounded-lg bg-muted p-1" role="group" aria-label="What to do">
          <button className={choice(flow === "single")} aria-pressed={flow === "single"} onClick={() => setFlow("single")}>Send messages</button>
          <button className={choice(flow === "campaign")} aria-pressed={flow === "campaign"} onClick={() => setFlow("campaign")}>Run a campaign</button>
        </div>
        <div className="flex rounded-lg bg-muted p-1" role="group" aria-label="Language">
          {(["curl", "Node.js", "PHP", "Python"] as const).map((l) => <button key={l} className={choice(lang === l)} aria-pressed={lang === l} onClick={() => setLang(l)}>{l}</button>)}
        </div>
      </div>
      {!secret && (
        <p className="flex flex-wrap items-center gap-3 rounded-md border border-border bg-card px-3 py-2 text-sm">
          Replace YOUR_TOKEN with an API token. <Button size="sm" variant="outline" onClick={() => navigate("/developers")}>Create a token</Button>
        </p>
      )}
      <ol className="flex flex-col gap-4">
        {(flow === "single" ? SINGLE : CAMPAIGN).map((s, i) => (
          <li key={s.title}>
            <Card>
              <CardHeader>
                <CardTitle>{i + 1}. {s.title}</CardTitle>
                <CardDescription>{s.text}</CardDescription>
              </CardHeader>
              <CardContent><Code text={snippet(lang, s.call, secret || "YOUR_TOKEN")} /></CardContent>
            </Card>
          </li>
        ))}
      </ol>
      <p className="text-sm text-muted-foreground">Each token has a limit of 120 requests a minute and a daily message limit, shown on the Tokens tab. Every request is listed in the Swagger docs. Only message people who agreed to hear from you.</p>
    </div>
  );
}
