import { State } from "centrifuge";
import { useEffect, useState } from "react";

import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { useRealtime } from "@/providers/realtime-context";

export default function DashboardPage() {
  const { client, connection } = useRealtime();

  const [rpcResult, setRpcResult] = useState("Waiting for RPC...");

  useEffect(() => {
    let active = true;

    async function ping() {
      try {
        const result = await client.rpc("system.ping", {});

        if (active && client.state === State.Connected) {
          setRpcResult(JSON.stringify(result.data) ?? "No response");
        }
      } catch {
        if (active && client.state === State.Connected) {
          setRpcResult("RPC failed");
        }
      }
    }

    if (connection === State.Connected) {
      void ping();
    }

    return () => {
      active = false;
    };
  }, [client, connection]);

  return (
    <div className="space-y-6">
      <h1 className="text-2xl font-semibold tracking-tight">Overview</h1>

      <Card className="rounded-md shadow-none">
        <CardHeader>
          <CardTitle>Realtime connection</CardTitle>
        </CardHeader>

        <CardContent className="space-y-4">
          <p className="text-sm text-muted-foreground">Status: {connection}</p>

          <pre className="rounded-md border bg-muted p-4 font-mono text-sm">
            {connection === State.Connected ? rpcResult : "Waiting for connection..."}
          </pre>
        </CardContent>
      </Card>
    </div>
  );
}
