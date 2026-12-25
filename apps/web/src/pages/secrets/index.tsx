import { useGetIdentity } from "@refinedev/core";

import { SecretsPanel } from "@/components/secrets/secrets-panel";
import { Card, CardContent } from "@/components/ui/card";
import type { Identity } from "@/lib/auth";
import { canManageSecrets } from "@/lib/secrets";
import { useWorkspace } from "@/providers/workspace-context";

export default function SecretsPage() {
  const { data: identity } = useGetIdentity<Identity>();
  const { activeWorkspace, status } = useWorkspace();

  if (status !== "ready" || !identity || !activeWorkspace) {
    return (
      <Card className="rounded-md">
        <CardContent className="py-8 text-sm text-muted-foreground">
          <output>Workspace unavailable or loading.</output>
        </CardContent>
      </Card>
    );
  }

  if (!canManageSecrets(activeWorkspace.role)) {
    return (
      <Card className="rounded-md">
        <CardContent className="py-8">
          <p role="alert" className="text-sm text-destructive">
            Only workspace owners and administrators may manage secrets.
          </p>
        </CardContent>
      </Card>
    );
  }

  return (
    <section className="space-y-6">
      <header className="space-y-1">
        <h1 className="text-2xl font-semibold tracking-tight">Secrets</h1>
        <p className="text-sm text-muted-foreground">{activeWorkspace.name}</p>
      </header>

      <SecretsPanel
        key={`${identity.id}:${activeWorkspace.id}`}
        userId={identity.id}
        scope={{ workspaceId: activeWorkspace.id }}
        title="Workspace secrets"
        readOnly={false}
        canDelete={activeWorkspace.role === "owner"}
      />
    </section>
  );
}
