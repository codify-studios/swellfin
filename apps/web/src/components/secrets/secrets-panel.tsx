import { useQuery, useQueryClient } from "@tanstack/react-query";
import { State } from "centrifuge";
import {
  HistoryIcon,
  KeyRoundIcon,
  PencilIcon,
  PlusIcon,
  PowerIcon,
  RefreshCwIcon,
  Trash2Icon,
} from "lucide-react";
import { useEffect, useState } from "react";
import { toast } from "sonner";

import { SecretActionDialog } from "@/components/secrets/secret-action-dialog";
import { SecretVersionsDialog } from "@/components/secrets/secret-versions-dialog";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import {
  isSecretAccessError,
  listSecrets,
  secretErrorMessage,
  secretListQueryKey,
  secretQueryKey,
  type SecretAction,
  type SecretScope,
} from "@/lib/secrets";
import { cn } from "@/lib/utils";
import { useRealtime } from "@/providers/realtime-context";
import { useSecretAccess } from "@/providers/secret-access-context";

type SecretsPanelProps = {
  userId: string;
  scope: SecretScope;
  title: string;
  readOnly: boolean;
  canDelete: boolean;
};

const dateFormatter = new Intl.DateTimeFormat(undefined, {
  dateStyle: "medium",
  timeStyle: "short",
});

export function SecretsPanel(props: SecretsPanelProps) {
  const access = useSecretAccess();

  if (!access.allowed || access.workspaceId !== props.scope.workspaceId) {
    return (
      <Card className="rounded-md">
        <CardContent className="space-y-2 py-5">
          <h2 className="text-base font-semibold">{props.title}</h2>
          <output className="text-sm text-muted-foreground">
            Secret access is being verified or is unavailable.
          </output>
        </CardContent>
      </Card>
    );
  }

  return (
    <SecretsManager
      key={`${props.userId}:${props.scope.workspaceId}:${props.scope.projectId ?? ""}:${props.scope.environmentId ?? ""}`}
      {...props}
    />
  );
}

function SecretsManager({ userId, scope, title, readOnly, canDelete }: SecretsPanelProps) {
  const { client, connection } = useRealtime();
  const { revoke } = useSecretAccess();
  const queryClient = useQueryClient();
  const [action, setAction] = useState<SecretAction | null>(null);

  const connected = connection === State.Connected;

  const query = useQuery({
    queryKey: secretListQueryKey(userId, scope),
    queryFn: () => listSecrets(client, scope),
    enabled: connected,
    staleTime: 0,
    gcTime: 0,
    retry: false,
  });

  useEffect(() => {
    if (isSecretAccessError(query.error)) {
      revoke();
    }
  }, [query.error, revoke]);

  const canWrite =
    connected && !readOnly && !query.isError && !query.isPending && !query.isFetching;

  const selected =
    action && action.kind !== "create"
      ? query.data?.find((secret) => secret.id === action.secret.id)
      : undefined;

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: secretQueryKey(userId, scope.workspaceId) });
  };

  return (
    <section className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="space-y-1">
          <h2 className="flex items-center gap-2 text-xl font-semibold tracking-tight">
            <KeyRoundIcon className="size-5 text-muted-foreground" />
            {title}
          </h2>
          <p className="text-sm text-muted-foreground">
            Encrypted values are write-only. Only metadata and version history are visible.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={!connected || query.isFetching}
            onClick={() => {
              void query.refetch();
            }}
            className="rounded-md"
          >
            <RefreshCwIcon className={cn("size-4", query.isFetching && "animate-spin")} />
            Refresh
          </Button>
          {!readOnly && (
            <Button
              type="button"
              disabled={!canWrite}
              onClick={() => setAction({ kind: "create" })}
              className="rounded-md"
            >
              <PlusIcon className="size-4" />
              New secret
            </Button>
          )}
        </div>
      </div>

      {readOnly && (
        <p className="rounded-md border bg-muted/40 p-3 text-sm text-muted-foreground">
          Restore the archived project or environment before changing its secrets.
        </p>
      )}

      {!connected ? (
        <output className="text-sm text-muted-foreground">Realtime connection unavailable.</output>
      ) : query.isError ? (
        <Card className="rounded-md">
          <CardContent className="py-6">
            <p className="text-sm text-destructive" role="alert">
              {secretErrorMessage(query.error)}
            </p>
          </CardContent>
        </Card>
      ) : query.isPending ? (
        <output className="text-sm text-muted-foreground">Loading secrets...</output>
      ) : query.data.length === 0 ? (
        <Card className="rounded-md">
          <CardContent className="flex flex-col items-center gap-2 py-10 text-center">
            <KeyRoundIcon className="size-6 text-muted-foreground" />
            <p className="text-sm font-medium">No secrets in this scope</p>
            <p className="text-xs text-muted-foreground">
              Add credentials or configuration values when needed.
            </p>
          </CardContent>
        </Card>
      ) : (
        <div className="space-y-3">
          {query.data.map((secret) => (
            <Card key={secret.id} className="rounded-md">
              <CardContent className="flex flex-col gap-3 py-4 lg:flex-row lg:items-center lg:justify-between">
                <div className="min-w-0 space-y-2">
                  <div className="flex flex-wrap items-center gap-2">
                    <h3 className="font-mono text-sm font-medium break-all">{secret.name}</h3>
                    <span
                      className={cn(
                        "rounded-md border px-2 py-0.5 text-xs",
                        secret.disabledAt === null
                          ? "text-emerald-500"
                          : "bg-muted text-muted-foreground",
                      )}
                    >
                      {secret.disabledAt === null ? "Enabled" : "Disabled"}
                    </span>
                  </div>
                  <p className="text-xs text-muted-foreground">
                    Version {secret.latestVersion} · Updated{" "}
                    <time dateTime={secret.updatedAt}>
                      {dateFormatter.format(new Date(secret.updatedAt))}
                    </time>
                  </p>
                </div>

                <div className="flex flex-wrap items-center gap-2">
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => setAction({ kind: "versions", secret })}
                    className="rounded-md"
                  >
                    <HistoryIcon className="size-4" />
                    Versions
                  </Button>

                  {!readOnly && (
                    <>
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        disabled={!canWrite}
                        onClick={() => setAction({ kind: "replace", secret })}
                        className="rounded-md"
                      >
                        <PencilIcon className="size-4" />
                        Replace value
                      </Button>
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        disabled={!canWrite}
                        onClick={() =>
                          setAction({
                            kind: secret.disabledAt === null ? "disable" : "enable",
                            secret,
                          })
                        }
                        className="rounded-md"
                      >
                        <PowerIcon className="size-4" />
                        {secret.disabledAt === null ? "Disable" : "Enable"}
                      </Button>
                      {canDelete && secret.disabledAt !== null && (
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          disabled={!canWrite}
                          onClick={() => setAction({ kind: "delete", secret })}
                          className="rounded-md text-destructive hover:text-destructive"
                        >
                          <Trash2Icon className="size-4" />
                          Delete
                        </Button>
                      )}
                    </>
                  )}
                </div>
              </CardContent>
            </Card>
          ))}
        </div>
      )}

      {action?.kind === "versions" && selected && !query.isError && (
        <SecretVersionsDialog
          key={selected.id}
          userId={userId}
          scope={scope}
          secret={selected}
          onClose={() => setAction(null)}
        />
      )}

      {action && action.kind !== "versions" && !query.isError && (
        <SecretActionDialog
          key={action.kind === "create" ? "create" : `${action.kind}:${action.secret.id}`}
          scope={scope}
          action={action}
          currentSecret={selected}
          disabled={!canWrite}
          canDelete={canDelete}
          onClose={() => setAction(null)}
          onCommitted={(message) => {
            setAction(null);
            toast.success(message);
          }}
          onSettled={invalidate}
        />
      )}
    </section>
  );
}
