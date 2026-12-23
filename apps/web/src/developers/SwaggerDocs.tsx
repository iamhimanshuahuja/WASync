import { useEffect, useRef } from "react";
import SwaggerUI from "swagger-ui-dist/swagger-ui-es-bundle.js";
import "swagger-ui-dist/swagger-ui.css";
import spec from "@wasync/api-contracts/openapi/public-api.json";
import { Button } from "@/components/ui/button";
import { BASE_URL } from "./kit";

const document_ = { ...spec, servers: [{ url: BASE_URL }] };

function download() {
  const a = document.createElement("a");
  a.href = URL.createObjectURL(new Blob([JSON.stringify(document_, null, 2)], { type: "application/json" }));
  a.download = "wasync-api.json";
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}

export default function SwaggerDocs({ secret }: { secret: string }) {
  const el = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const node = document.createElement("div"); // a fresh node per mount: Swagger UI has no unmount
    el.current!.replaceChildren(node);
    const ui = SwaggerUI({
      spec: document_,
      domNode: node,
      deepLinking: false,
      docExpansion: "list",
      defaultModelsExpandDepth: 0,
      persistAuthorization: false, // tokens never go to localStorage
      validatorUrl: null, // don't send the document to swagger.io
      onComplete: () => { if (secret) ui.preauthorizeApiKey("apiToken", secret); },
    });
    return () => node.remove();
  }, [secret]);
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-sm text-muted-foreground">
          {secret ? "Your new token is already filled in. " : "Press Authorize and paste an API token. "}
          "Try it out" uses your real account, so messages you send here really go out.
        </p>
        <Button size="sm" variant="outline" onClick={download}>Download for Postman (OpenAPI)</Button>
      </div>
      {/* Swagger UI's stylesheet is made for a light page. */}
      <div ref={el} className="rounded-xl border border-border bg-white pb-6 text-black [color-scheme:light]" />
    </div>
  );
}
