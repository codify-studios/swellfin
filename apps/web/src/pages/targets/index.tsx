import { useGetIdentity } from "@refinedev/core";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { State } from "centrifuge";
import {
  ArchiveIcon,
  PencilIcon,
  PlusIcon,
  RefreshCwIcon,
  RotateCcwIcon,
  ServerIcon,
} from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";

import { TargetFormDialog, type TargetFormValues } from "@/components/targets/target-form-dialog";
import {
  TargetLifecycleDialog,
  type TargetLifecycleAction,
} from "@/components/targets/target-lifecycle-dialog";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import type { Identity } from "@/lib/auth";
import {
  archiveTarget,
  createTarget,
  getTargetErrorCode,
  listTargetProviders,
  listTargets,
  restoreTarget,
  retryTargetQuery,
  targetListQueryKey,
  targetProviderLabel,
  targetProvidersQueryKey,
  targetQueryKey,
  updateTarget,
  type DeploymentTarget,
} from "@/lib/targets";
import { cn } from "@/lib/utils";
import { useRealtime } from "@/providers/realtime-context";
import { useWorkspace } from "@/providers/workspace-context";

type TargetDialog =
  | { kind: "create" }
  | { kind: "edit"; target: DeploymentTarget }
  | { kind: "lifecycle"; action: TargetLifecycleAction; target: DeploymentTarget };

type TargetMutation =
  | { action: "create"; values: TargetFormValues }
  | { action: "update"; targetId: string; values: TargetFormValues }
  | { action: "archive" | "restore"; targetId: string };

type TargetScreenProps = {
  userId: string;
  workspaceId: string;
  workspaceName: string;
  canManage: boolean;
};

const successMessages = {
  create: "Deployment target created.",
  update: "Deployment target updated.",
  archive: "Deployment target archived.",
  restore: "Deployment target restored.",
};

function listErrorMessage(error: unknown): string {
  switch (getTargetErrorCode(error)) {
    case 101:
      return "Your session is no longer valid. Please sign in again.";
    case 103:
      return "You do not have permission to access these deployment targets.";
    default:
      return "Deployment targets could not be loaded.";
  }
}

function TargetMessage({ message, error = false }: { message: string; error?: boolean }) {
  return (
    <Card className="rounded-md">
      <CardContent
        className={cn("py-8 text-sm", error ? "text-destructive" : "text-muted-foreground")}
      >
        {error ? <p role="alert">{message}</p> : <output>{message}</output>}
      </CardContent>
    </Card>
  );
}

function TargetScreen({ userId, workspaceId, workspaceName, canManage }: TargetScreenProps) {
  const { client, connection } = useRealtime();
  const queryClient = useQueryClient();
  const [archived, setArchived] = useState(false);
  const [dialog, setDialog] = useState<TargetDialog | null>(null);

  const connected = connection === State.Connected;

  const query = useQuery({
    queryKey: targetListQueryKey(userId, workspaceId, archived),
    queryFn: () => listTargets(client, workspaceId, archived),
    enabled: connected,
    staleTime: 0,
    gcTime: 0,
    retry: retryTargetQuery,
  });

  const providers = useQuery({
    queryKey: targetProvidersQueryKey(userId, workspaceId),
    queryFn: () => listTargetProviders(client, workspaceId),
    enabled: connected && canManage && dialog?.kind === "create",
    staleTime: 0,
    gcTime: 0,
    retry: retryTargetQuery,
  });

  const mutation = useMutation<DeploymentTarget, unknown, TargetMutation>({
    mutationFn: (input: TargetMutation) => {
      if (client.state !== State.Connected || !canManage) {
        throw new Error("Target management unavailable.");
      }

      switch (input.action) {
        case "create":
          return createTarget(client, {
            workspaceId,
            ...input.values,
          });

        case "update":
          return updateTarget(client, {
            workspaceId,
            targetId: input.targetId,
            name: input.values.name,
            slug: input.values.slug,
            description: input.values.description,
          });

        case "archive":
          return archiveTarget(client, { workspaceId, targetId: input.targetId });

        case "restore":
          return restoreTarget(client, { workspaceId, targetId: input.targetId });
      }

      throw new Error("Unsupported target operation.");
    },
    retry: false,
    networkMode: "always",
    onSuccess: (_result, input) => {
      setDialog(null);
      toast.success(successMessages[input.action]);
    },
    onSettled: async () => {
      await queryClient.invalidateQueries({
        queryKey: targetQueryKey(userId, workspaceId),
      });
    },
  });

  const canMutate =
    connected &&
    canManage &&
    !query.isError &&
    !query.isPending &&
    !query.isFetching &&
    !mutation.isPending;

  const currentTarget =
    dialog && dialog.kind !== "create"
      ? query.data?.find((item) => item.id === dialog.target.id)
      : undefined;

  const openDialog = (next: TargetDialog) => {
    if (!canMutate) {
      return;
    }
    mutation.reset();
    setDialog(next);
  };

  const closeDialog = () => {
    if (mutation.isPending) {
      return;
    }
    setDialog(null);
    mutation.reset();
  };

  const handleFormSubmit = (values: TargetFormValues) => {
    if (!canMutate || !dialog || dialog.kind === "lifecycle") {
      return;
    }

    if (dialog.kind === "create") {
      if (
        archived ||
        providers.isError ||
        providers.isFetching ||
        !providers.data?.some((item) => item.id === values.provider)
      ) {
        return;
      }
      mutation.mutate({ action: "create", values });
      return;
    }

    if (
      !currentTarget ||
      currentTarget.updatedAt !== dialog.target.updatedAt ||
      currentTarget.archivedAt !== null ||
      currentTarget.provider !== values.provider
    ) {
      return;
    }

    mutation.mutate({ action: "update", targetId: currentTarget.id, values });
  };

  const handleLifecycleConfirm = () => {
    if (
      !canMutate ||
      !dialog ||
      dialog.kind !== "lifecycle" ||
      !currentTarget ||
      currentTarget.updatedAt !== dialog.target.updatedAt ||
      currentTarget.archivedAt !== dialog.target.archivedAt ||
      (currentTarget.archivedAt === null) !== (dialog.action === "archive")
    ) {
      return;
    }

    mutation.mutate({ action: dialog.action, targetId: currentTarget.id });
  };

  return (
    <>
      <header className="flex flex-wrap items-center justify-between gap-4">
        <div className="space-y-1">
          <h1 className="text-2xl font-semibold tracking-tight">Deployment Targets</h1>
          <p className="text-sm text-muted-foreground">{workspaceName}</p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={!connected || query.isFetching || mutation.isPending}
            className="rounded-md"
            onClick={() => {
              void query.refetch();
            }}
          >
            <RefreshCwIcon className={cn("size-4", query.isFetching && "animate-spin")} />
            Refresh
          </Button>

          {!archived && canManage && (
            <Button
              type="button"
              disabled={!canMutate}
              className="rounded-md"
              onClick={() => {
                openDialog({ kind: "create" });
              }}
            >
              <PlusIcon className="size-4" />
              New target
            </Button>
          )}
        </div>
      </header>

      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          variant={archived ? "outline" : "default"}
          size="sm"
          aria-pressed={!archived}
          disabled={mutation.isPending || dialog !== null}
          className="rounded-md"
          onClick={() => {
            setArchived(false);
          }}
        >
          <ServerIcon className="size-4" />
          Active
        </Button>
        <Button
          type="button"
          variant={archived ? "default" : "outline"}
          size="sm"
          aria-pressed={archived}
          disabled={mutation.isPending || dialog !== null}
          className="rounded-md"
          onClick={() => {
            setArchived(true);
          }}
        >
          <ArchiveIcon className="size-4" />
          Archived
        </Button>
      </div>

      {query.isError ? (
        <TargetMessage message={listErrorMessage(query.error)} error />
      ) : query.isPending ? (
        <TargetMessage message="Loading deployment targets..." />
      ) : query.data.length === 0 ? (
        <Card className="rounded-md border-dashed">
          <CardContent className="flex flex-col items-center gap-3 py-16 text-center">
            <div className="flex size-12 items-center justify-center rounded-md border bg-muted">
              {archived ? (
                <ArchiveIcon className="size-6 text-muted-foreground" />
              ) : (
                <ServerIcon className="size-6 text-muted-foreground" />
              )}
            </div>
            <h2 className="font-medium">
              {archived ? "No archived targets" : "No deployment targets yet"}
            </h2>
            <p className="text-sm text-muted-foreground">
              {archived
                ? "Archived targets will appear here."
                : canManage
                  ? "Create a Docker or Podman target to assign deployment environments."
                  : "This workspace does not contain any active deployment targets."}
            </p>
          </CardContent>
        </Card>
      ) : (
        <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
          {query.data.map((target) => (
            <Card key={target.id} className="flex h-full flex-col rounded-md">
              <CardHeader>
                <div className="flex items-start gap-3">
                  <div className="flex size-10 shrink-0 items-center justify-center rounded-md border bg-muted">
                    {archived ? (
                      <ArchiveIcon className="size-5 text-muted-foreground" />
                    ) : (
                      <ServerIcon className="size-5" />
                    )}
                  </div>
                  <div className="min-w-0 flex-1 space-y-1">
                    <CardTitle className="wrap-break-word">{target.name}</CardTitle>
                    <CardDescription className="font-mono break-all">{target.slug}</CardDescription>
                  </div>
                </div>
              </CardHeader>
              <CardContent className="flex flex-1 flex-col gap-3">
                <dl className="space-y-2 text-sm">
                  <div className="flex flex-wrap items-center justify-between gap-1">
                    <dt className="text-muted-foreground">Provider</dt>
                    <dd className="font-medium">{targetProviderLabel(target.provider)}</dd>
                  </div>
                  {archived && target.archivedAt && (
                    <div className="flex flex-wrap items-center justify-between gap-1">
                      <dt className="text-muted-foreground">Archived</dt>
                      <dd>
                        <time dateTime={target.archivedAt}>
                          {new Date(target.archivedAt).toLocaleDateString()}
                        </time>
                      </dd>
                    </div>
                  )}
                </dl>
                {target.description && (
                  <p className="text-sm leading-relaxed wrap-break-word whitespace-pre-wrap text-muted-foreground">
                    {target.description}
                  </p>
                )}
                {canManage && (
                  <div className="mt-auto flex flex-wrap items-center gap-2 border-t pt-3">
                    {!archived && (
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        disabled={!canMutate}
                        aria-label={`Edit ${target.name}`}
                        onClick={() => {
                          openDialog({ kind: "edit", target });
                        }}
                      >
                        <PencilIcon className="size-4" />
                        Edit
                      </Button>
                    )}
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={!canMutate}
                      aria-label={`${archived ? "Restore" : "Archive"} ${target.name}`}
                      onClick={() => {
                        openDialog({
                          kind: "lifecycle",
                          action: archived ? "restore" : "archive",
                          target,
                        });
                      }}
                    >
                      {archived ? (
                        <RotateCcwIcon className="size-4" />
                      ) : (
                        <ArchiveIcon className="size-4" />
                      )}
                      {archived ? "Restore" : "Archive"}
                    </Button>
                  </div>
                )}
              </CardContent>
            </Card>
          ))}
        </div>
      )}

      {(dialog?.kind === "create" || dialog?.kind === "edit") && (
        <TargetFormDialog
          key={dialog.kind === "create" ? "create" : `edit:${dialog.target.id}`}
          workspaceName={workspaceName}
          target={dialog.kind === "edit" ? dialog.target : undefined}
          currentTarget={currentTarget}
          providers={providers.data ?? []}
          providersLoading={providers.isPending || providers.isFetching}
          providersError={providers.isError}
          onReloadProviders={() => {
            void providers.refetch();
          }}
          disabled={!canMutate}
          pending={mutation.isPending}
          error={mutation.error}
          onSubmit={handleFormSubmit}
          onClose={closeDialog}
        />
      )}

      {dialog?.kind === "lifecycle" && (
        <TargetLifecycleDialog
          key={`${dialog.action}:${dialog.target.id}`}
          target={dialog.target}
          currentTarget={currentTarget}
          action={dialog.action}
          disabled={!canMutate}
          pending={mutation.isPending}
          error={mutation.error}
          onConfirm={handleLifecycleConfirm}
          onClose={closeDialog}
        />
      )}
    </>
  );
}

export default function TargetsPage() {
  const { data: identity } = useGetIdentity<Identity>();
  const { connection } = useRealtime();
  const { activeWorkspace, status } = useWorkspace();

  return (
    <section className="space-y-6">
      {connection === State.Connected && status === "ready" && identity?.id && activeWorkspace ? (
        <TargetScreen
          key={`${identity.id}:${activeWorkspace.id}`}
          userId={identity.id}
          workspaceId={activeWorkspace.id}
          workspaceName={activeWorkspace.name}
          canManage={activeWorkspace.role === "owner" || activeWorkspace.role === "admin"}
        />
      ) : (
        <>
          <h1 className="text-2xl font-semibold tracking-tight">Deployment Targets</h1>
          <TargetMessage
            message={
              connection !== State.Connected
                ? "Realtime connection unavailable."
                : status === "error"
                  ? "Workspaces could not be loaded."
                  : status === "loading" || !identity?.id
                    ? "Loading workspace..."
                    : "No workspace selected."
            }
            error={status === "error"}
          />
        </>
      )}
    </section>
  );
}
