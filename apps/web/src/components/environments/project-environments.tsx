import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { State } from "centrifuge";
import {
  ArchiveIcon,
  LayersIcon,
  KeyRoundIcon,
  ServerIcon,
  PencilIcon,
  PlusIcon,
  RefreshCwIcon,
  RotateCcwIcon,
  Trash2Icon,
} from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";

import {
  EnvironmentFormDialog,
  type EnvironmentFormValues,
} from "@/components/environments/environment-form-dialog";
import {
  EnvironmentLifecycleDialog,
  type EnvironmentLifecycleAction,
} from "@/components/environments/environment-lifecycle-dialog";
import { EnvironmentTargetDialog } from "@/components/environments/environment-target-dialog";
import { SecretsPanel } from "@/components/secrets/secrets-panel";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import {
  archiveEnvironment,
  bindEnvironmentTarget,
  unbindEnvironmentTarget,
  createEnvironment,
  deleteEnvironment,
  environmentListQueryKey,
  environmentProjectQueryKey,
  getEnvironmentErrorCode,
  listEnvironments,
  restoreEnvironment,
  updateEnvironment,
  type DeleteEnvironmentResult,
  type Environment,
} from "@/lib/environments";
import type { Project } from "@/lib/projects";
import { secretQueryKey } from "@/lib/secrets";
import {
  listTargets,
  retryTargetQuery,
  targetListQueryKey,
  targetProviderLabel,
} from "@/lib/targets";
import { cn } from "@/lib/utils";
import { useRealtime } from "@/providers/realtime-context";

type ProjectEnvironmentsProps = {
  userId: string;
  project: Project;
  canEdit: boolean;
  canManageLifecycle: boolean;
  canDelete: boolean;
  refreshing: boolean;
};

type EnvironmentDialog =
  | { kind: "create" }
  | { kind: "edit"; environment: Environment }
  | { kind: "target"; environment: Environment }
  | {
      kind: "lifecycle";
      action: EnvironmentLifecycleAction;
      environment: Environment;
    };

type MutationInput =
  | {
      action: "create";
      values: EnvironmentFormValues;
    }
  | {
      action: "update";
      environmentId: string;
      values: EnvironmentFormValues;
    }
  | {
      action: "archive" | "restore";
      environmentId: string;
    }
  | {
      action: "delete";
      environmentId: string;
      confirmationSlug: string;
    }
  | {
      action: "bindTarget";
      environmentId: string;
      targetId: string;
    }
  | {
      action: "unbindTarget";
      environmentId: string;
    };

const successMessages = {
  create: "Environment created.",
  update: "Environment updated.",
  archive: "Environment archived.",
  restore: "Environment restored.",
  delete: "Environment permanently deleted.",
  bindTarget: "Deployment target assigned.",
  unbindTarget: "Deployment target assignment removed.",
};

function getListErrorMessage(error: unknown): string {
  switch (getEnvironmentErrorCode(error)) {
    case 101:
      return "Your session is no longer valid. Please sign in again.";

    case 103:
      return "You do not have permission to access these environments.";

    case 107:
      return "The environment request is invalid.";

    case 404:
      return "This project could not be found.";

    default:
      return "Environments could not be loaded.";
  }
}

export function ProjectEnvironments({
  userId,
  project,
  canEdit,
  canManageLifecycle,
  canDelete,
  refreshing,
}: ProjectEnvironmentsProps) {
  const { client, connection } = useRealtime();
  const queryClient = useQueryClient();

  const [archived, setArchived] = useState(false);
  const [dialog, setDialog] = useState<EnvironmentDialog | null>(null);
  const [expandedSecretEnvironment, setExpandedSecretEnvironment] = useState<string | null>(null);

  const connected = connection === State.Connected;

  const projectArchived = project.archivedAt !== null;

  const query = useQuery({
    queryKey: environmentListQueryKey(userId, project.workspaceId, project.id, archived),

    queryFn: () => listEnvironments(client, project.workspaceId, project.id, archived),

    enabled: connected,

    staleTime: 0,
    gcTime: 0,

    retry: (failureCount, error) => {
      const code = getEnvironmentErrorCode(error);

      if (code === 101 || code === 103 || code === 107 || code === 404) {
        return false;
      }

      return failureCount < 1;
    },
  });

  const targetsQuery = useQuery({
    queryKey: targetListQueryKey(userId, project.workspaceId),
    queryFn: () => listTargets(client, project.workspaceId),
    enabled: connected,
    staleTime: 0,
    gcTime: 0,
    retry: retryTargetQuery,
  });

  const mutation = useMutation<Environment | DeleteEnvironmentResult, unknown, MutationInput>({
    mutationFn: (input: MutationInput) => {
      if (client.state !== State.Connected) {
        throw new Error("Realtime connection unavailable.");
      }

      if (projectArchived) {
        throw new Error("Archived projects are read-only.");
      }

      const scope = {
        workspaceId: project.workspaceId,
        projectId: project.id,
      };

      switch (input.action) {
        case "create":
          return createEnvironment(client, {
            ...scope,
            ...input.values,
          });

        case "update":
          return updateEnvironment(client, {
            ...scope,
            environmentId: input.environmentId,
            ...input.values,
          });

        case "archive":
          return archiveEnvironment(client, {
            ...scope,
            environmentId: input.environmentId,
          });

        case "restore":
          return restoreEnvironment(client, {
            ...scope,
            environmentId: input.environmentId,
          });

        case "bindTarget":
          if (!canManageLifecycle) {
            throw new Error("Target management unavailable.");
          }

          return bindEnvironmentTarget(client, {
            ...scope,
            environmentId: input.environmentId,
            targetId: input.targetId,
          });

        case "unbindTarget":
          if (!canManageLifecycle) {
            throw new Error("Target management unavailable.");
          }

          return unbindEnvironmentTarget(client, {
            ...scope,
            environmentId: input.environmentId,
          });

        case "delete":
          return deleteEnvironment(client, {
            ...scope,
            environmentId: input.environmentId,
            confirmationSlug: input.confirmationSlug,
          });
      }

      throw new Error("Unsupported environment operation.");
    },

    retry: false,

    networkMode: "always",

    onSuccess: (_result, input) => {
      setDialog(null);

      toast.success(successMessages[input.action]);
    },

    onSettled: async (_result, _error, input) => {
      await queryClient.invalidateQueries({
        queryKey: environmentProjectQueryKey(userId, project.workspaceId, project.id),
      });

      if (input.action === "bindTarget" || input.action === "unbindTarget") {
        await queryClient.invalidateQueries({
          queryKey: targetListQueryKey(userId, project.workspaceId),
        });
      }
    },
  });

  const canMutate =
    connected &&
    !projectArchived &&
    !refreshing &&
    !query.isError &&
    !query.isPending &&
    !query.isFetching &&
    !mutation.isPending;

  const currentEnvironment =
    dialog && dialog.kind !== "create"
      ? query.data?.find((environment) => environment.id === dialog.environment.id)
      : undefined;

  const openDialog = (nextDialog: EnvironmentDialog) => {
    if (!canMutate) {
      return;
    }

    mutation.reset();

    setDialog(nextDialog);
  };

  const closeDialog = () => {
    if (mutation.isPending) {
      return;
    }

    setDialog(null);

    mutation.reset();
  };

  const handleFormSubmit = (values: EnvironmentFormValues) => {
    if (!canMutate || !canEdit || !dialog || (dialog.kind !== "create" && dialog.kind !== "edit")) {
      return;
    }

    if (dialog.kind === "create") {
      mutation.mutate({
        action: "create",
        values,
      });

      return;
    }

    if (
      !currentEnvironment ||
      currentEnvironment.archivedAt !== null ||
      currentEnvironment.updatedAt !== dialog.environment.updatedAt
    ) {
      return;
    }

    mutation.mutate({
      action: "update",
      environmentId: dialog.environment.id,
      values,
    });
  };

  const handleTargetSubmit = (targetId: string | null) => {
    if (
      !canMutate ||
      !canManageLifecycle ||
      !dialog ||
      dialog.kind !== "target" ||
      !currentEnvironment ||
      currentEnvironment.archivedAt !== null ||
      currentEnvironment.updatedAt !== dialog.environment.updatedAt ||
      currentEnvironment.deploymentTargetId !== dialog.environment.deploymentTargetId ||
      currentEnvironment.deploymentTargetId === targetId ||
      targetsQuery.isPending ||
      targetsQuery.isFetching ||
      targetsQuery.isError
    ) {
      return;
    }

    if (targetId === null) {
      mutation.mutate({
        action: "unbindTarget",
        environmentId: currentEnvironment.id,
      });

      return;
    }

    if (
      !targetsQuery.data?.some((target) => target.id === targetId && target.archivedAt === null)
    ) {
      return;
    }

    mutation.mutate({
      action: "bindTarget",
      environmentId: currentEnvironment.id,
      targetId,
    });
  };

  const handleLifecycleConfirm = (confirmationSlug: string) => {
    if (
      !canMutate ||
      !dialog ||
      dialog.kind !== "lifecycle" ||
      !currentEnvironment ||
      currentEnvironment.updatedAt !== dialog.environment.updatedAt ||
      currentEnvironment.archivedAt !== dialog.environment.archivedAt
    ) {
      return;
    }

    const environmentArchived = currentEnvironment.archivedAt !== null;

    switch (dialog.action) {
      case "archive":
        if (!canManageLifecycle || environmentArchived) {
          return;
        }

        mutation.mutate({
          action: "archive",
          environmentId: currentEnvironment.id,
        });

        break;

      case "restore":
        if (!canManageLifecycle || !environmentArchived) {
          return;
        }

        mutation.mutate({
          action: "restore",
          environmentId: currentEnvironment.id,
        });

        break;

      case "delete":
        if (!canDelete || !environmentArchived || confirmationSlug !== currentEnvironment.slug) {
          return;
        }

        mutation.mutate({
          action: "delete",
          environmentId: currentEnvironment.id,
          confirmationSlug,
        });

        break;
    }
  };

  return (
    <section aria-labelledby="project-environments-heading" className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <h2 id="project-environments-heading" className="text-xl font-semibold tracking-tight">
          Environments
        </h2>

        <div className="flex flex-wrap items-center gap-2">
          {!projectArchived && canEdit && (
            <Button
              type="button"
              disabled={!canMutate}
              className="rounded-md"
              onClick={() => {
                openDialog({ kind: "create" });
              }}
            >
              <PlusIcon className="size-4" />
              New environment
            </Button>
          )}

          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={
              !connected || query.isFetching || targetsQuery.isFetching || mutation.isPending
            }
            className="rounded-md"
            onClick={() => {
              void query.refetch();
              void targetsQuery.refetch();
              void queryClient.invalidateQueries({
                queryKey: secretQueryKey(userId, project.workspaceId),
              });
            }}
          >
            <RefreshCwIcon
              className={cn(
                "size-4",
                (query.isFetching || targetsQuery.isFetching) && "animate-spin",
              )}
            />
            Refresh
          </Button>
        </div>
      </div>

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
            setExpandedSecretEnvironment(null);
          }}
        >
          <LayersIcon className="size-4" />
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
            setExpandedSecretEnvironment(null);
          }}
        >
          <ArchiveIcon className="size-4" />
          Archived
        </Button>
      </div>

      {projectArchived && (
        <p className="rounded-md border bg-muted/40 p-3 text-sm text-muted-foreground">
          Restore this project before making changes to its environments.
        </p>
      )}

      {!connected ? (
        <Card className="rounded-md">
          <CardContent className="py-8 text-sm text-muted-foreground">
            <output>Realtime connection unavailable.</output>
          </CardContent>
        </Card>
      ) : query.isError ? (
        <Card className="rounded-md">
          <CardContent className="py-8 text-sm text-destructive">
            <p role="alert">{getListErrorMessage(query.error)}</p>
          </CardContent>
        </Card>
      ) : query.isPending ? (
        <div className="space-y-3">
          <output className="sr-only">Loading environments...</output>

          <div aria-hidden="true" className="space-y-3">
            <Skeleton className="h-24 rounded-md" />
            <Skeleton className="h-24 rounded-md" />
          </div>
        </div>
      ) : query.data.length === 0 ? (
        <Card className="rounded-md">
          <CardContent className="flex flex-col items-center gap-3 py-12 text-center">
            <div className="flex size-11 items-center justify-center rounded-md border bg-muted">
              {archived ? (
                <ArchiveIcon className="size-5 text-muted-foreground" />
              ) : (
                <LayersIcon className="size-5 text-muted-foreground" />
              )}
            </div>

            <div className="space-y-1">
              <p className="text-sm font-medium">
                {archived ? "No archived environments" : "No environments yet"}
              </p>

              <p className="text-sm text-muted-foreground">
                {archived
                  ? "Archived environments will appear here."
                  : "This project does not contain any active environments."}
              </p>
            </div>
          </CardContent>
        </Card>
      ) : (
        <div className="space-y-3">
          {query.data.map((environment) => {
            const target = targetsQuery.data?.find(
              (item) => item.id === environment.deploymentTargetId,
            );

            return (
              <Card key={environment.id} className="rounded-md">
                <CardContent className="flex flex-col gap-4 py-4 sm:flex-row sm:items-start sm:justify-between">
                  <div className="flex min-w-0 items-start gap-3">
                    <div className="flex size-10 shrink-0 items-center justify-center rounded-md border bg-muted">
                      {archived ? (
                        <ArchiveIcon className="size-5 text-muted-foreground" />
                      ) : (
                        <LayersIcon className="size-5" />
                      )}
                    </div>

                    <div className="min-w-0 space-y-1">
                      <h3 className="text-sm font-semibold wrap-break-word">{environment.name}</h3>

                      <p className="font-mono text-xs break-all text-muted-foreground">
                        {environment.slug}
                      </p>

                      <div className="flex flex-wrap items-center gap-1.5 pt-1 text-xs text-muted-foreground">
                        <ServerIcon className="size-3.5 shrink-0" />
                        <span>Deployment target:</span>
                        <span className="font-medium wrap-break-word text-foreground">
                          {environment.deploymentTargetId === null
                            ? "Not assigned"
                            : targetsQuery.isError
                              ? "Unavailable"
                              : target
                                ? `${target.name} (${targetProviderLabel(target.provider)})`
                                : targetsQuery.isPending || targetsQuery.isFetching
                                  ? "Loading..."
                                  : "Unavailable"}
                        </span>
                      </div>

                      {environment.description && (
                        <p className="pt-1 text-sm leading-relaxed wrap-break-word whitespace-pre-wrap text-muted-foreground">
                          {environment.description}
                        </p>
                      )}
                    </div>
                  </div>

                  <div className="flex flex-wrap items-center gap-2">
                    {canManageLifecycle && (
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        aria-expanded={expandedSecretEnvironment === environment.id}
                        className="rounded-md"
                        onClick={() => {
                          setExpandedSecretEnvironment((previous) =>
                            previous === environment.id ? null : environment.id,
                          );
                        }}
                      >
                        <KeyRoundIcon className="size-4" />
                        {expandedSecretEnvironment === environment.id ? "Hide secrets" : "Secrets"}
                      </Button>
                    )}

                    {!projectArchived && (
                      <>
                        {!archived && canEdit && (
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            disabled={!canMutate}
                            className="rounded-md"
                            onClick={() => {
                              openDialog({
                                kind: "edit",
                                environment,
                              });
                            }}
                          >
                            <PencilIcon className="size-4" />
                            Edit
                          </Button>
                        )}

                        {!archived && canManageLifecycle && (
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            disabled={!canMutate}
                            className="rounded-md"
                            onClick={() => {
                              openDialog({
                                kind: "target",
                                environment,
                              });
                            }}
                          >
                            <ServerIcon className="size-4" />
                            {environment.deploymentTargetId === null
                              ? "Assign target"
                              : "Change target"}
                          </Button>
                        )}

                        {canManageLifecycle && (
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            disabled={!canMutate}
                            className="rounded-md"
                            onClick={() => {
                              openDialog({
                                kind: "lifecycle",
                                action: archived ? "restore" : "archive",
                                environment,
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
                        )}

                        {archived && canDelete && (
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            disabled={!canMutate}
                            className="rounded-md text-destructive hover:text-destructive"
                            onClick={() => {
                              openDialog({
                                kind: "lifecycle",
                                action: "delete",
                                environment,
                              });
                            }}
                          >
                            <Trash2Icon className="size-4" />
                            Delete
                          </Button>
                        )}
                      </>
                    )}
                  </div>
                </CardContent>

                {canManageLifecycle && expandedSecretEnvironment === environment.id && (
                  <CardContent className="border-t py-4">
                    <SecretsPanel
                      userId={userId}
                      scope={{
                        workspaceId: project.workspaceId,
                        projectId: project.id,
                        environmentId: environment.id,
                      }}
                      title="Environment secrets"
                      readOnly={projectArchived || environment.archivedAt !== null}
                      canDelete={canDelete}
                    />
                  </CardContent>
                )}
              </Card>
            );
          })}
        </div>
      )}

      {dialog?.kind === "create" && (
        <EnvironmentFormDialog
          key="create"
          projectName={project.name}
          disabled={!canMutate || !canEdit}
          pending={mutation.isPending}
          error={mutation.error}
          onSubmit={handleFormSubmit}
          onClose={closeDialog}
        />
      )}

      {dialog?.kind === "edit" && (
        <EnvironmentFormDialog
          key={`edit:${dialog.environment.id}`}
          projectName={project.name}
          environment={dialog.environment}
          currentEnvironment={currentEnvironment}
          disabled={!canMutate || !canEdit}
          pending={mutation.isPending}
          error={mutation.error}
          onSubmit={handleFormSubmit}
          onClose={closeDialog}
        />
      )}

      {dialog?.kind === "target" && (
        <EnvironmentTargetDialog
          key={`target:${dialog.environment.id}`}
          environment={dialog.environment}
          currentEnvironment={currentEnvironment}
          targets={targetsQuery.isError ? [] : (targetsQuery.data ?? [])}
          targetsLoading={targetsQuery.isPending || targetsQuery.isFetching}
          targetsError={targetsQuery.isError}
          disabled={!canMutate || !canManageLifecycle}
          pending={mutation.isPending}
          error={mutation.error}
          onReloadTargets={() => {
            void targetsQuery.refetch();
          }}
          onSubmit={handleTargetSubmit}
          onClose={closeDialog}
        />
      )}

      {dialog?.kind === "lifecycle" && (
        <EnvironmentLifecycleDialog
          key={`${dialog.action}:${dialog.environment.id}`}
          action={dialog.action}
          environment={dialog.environment}
          currentEnvironment={currentEnvironment}
          disabled={!canMutate || (dialog.action === "delete" ? !canDelete : !canManageLifecycle)}
          pending={mutation.isPending}
          error={mutation.error}
          onConfirm={handleLifecycleConfirm}
          onClose={closeDialog}
        />
      )}
    </section>
  );
}
