import { useState } from "react";
import { backend, ApiError } from "@/lib/api";
import { navigate } from "@/lib/router";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Button } from "@/components/ui/button";

export function ExitPage() {
  const [state, setState] = useState<"ask" | "bye" | string>("ask");
  const exit = async () => {
    try {
      await backend.exit!(true);
      setState("bye");
    } catch (e) {
      setState(e instanceof ApiError ? e.message : String(e));
    }
  };
  if (state === "bye") return <p>WASync has stopped. Pending messages will continue when you start it again.</p>;
  return (
    <Card className="max-w-lg">
      <CardHeader>
        <CardTitle>Exit WASync?</CardTitle>
        <CardDescription>Campaigns are running. If you exit, pending messages will not be sent until you open WASync again. Progress is saved.</CardDescription>
      </CardHeader>
      <CardContent className="flex gap-2">
        <Button variant="destructive" onClick={exit}>Exit and stop sending</Button>
        <Button variant="outline" onClick={() => navigate("/")}>Keep running</Button>
        {state !== "ask" && <p className="text-sm text-destructive">{state}</p>}
      </CardContent>
    </Card>
  );
}
