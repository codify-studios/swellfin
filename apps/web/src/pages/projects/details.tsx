import { useGetIdentity } from "@refinedev/core";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { State } from "centrifuge";
import { ArchiveIcon, ArrowLeftIcon, FolderIcon, RefreshCwIcon } from "lucide-react";
import type { ReactNode } from "react";
import { Link, useNavigate, useParams } from "react-router";
import { toast } from "sonner";

import { ProjectEnvironments } from "@/components/environments/project-environments";
import { DeleteProjectDialog } from "@/components/projects/delete-project-dialog";
import { EditProjectDialog } from "@/components/projects/edit-project-dialog";
import { ProjectLifecycleDialog } from "@/components/projects/project-lifecycle-dialog";
import { SecretsPanel } from "@/components/secrets/secrets-panel";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import type { Identity } from "@/lib/auth";
import { environmentProjectQueryKey } from "@/lib/environments";
import {
  deleteProject,
  getProject,
  getProjectErrorCode,
  projectDetailQueryKey,
  projectQueryKey,
  projectsPath,
  type DeleteProjectInput,
  type Project,
} from "@/lib/projects";
import { secretQueryKey } from "@/lib/secrets";
import { targetQueryKey } from "@/lib/targets";
import { cn } from "@/lib/utils";
import { useRealtime } from "@/providers/realtime-context";
import { useWorkspace } from "@/providers/workspace-context";

const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;

const NIL_UUID = "00000000-0000-0000-0000-000000000000";

const dateFormatter = new Intl.DateTimeFormat(undefined, {
  dateStyle: "medium",
  timeStyle: "short",
});

type ProjectDetailsScreenProps = {
  userId: string | undefined;
  workspaceId: string | undefined;
  projectId: string | undefined;
};

function isUUID(value: string | undefined): value is string {
  return typeof value === "string" && value !== NIL_UUID && UUID_PATTERN.test(value);
}

function formatDate(value: string): string {
  const date = new Date(value);

  if (Number.isNaN(date.getTime())) {
    return "Unavailable";
  }

  return dateFormatter.format(date);
}

function projectErrorMessage(error: unknown): string {
  switch (getProjectErrorCode(error)) {
    case 101:
      return "Your session is no longer valid. Please sign in again.";

    case 103:
      return "You do not have permission to access this project.";

    case 107:
      return "The project request is invalid.";

    case 404:
      return "This project could not be found.";

    default:
      return "Project details could not be loaded.";
  }
}

function ProjectDetailMessage({ message, error = false }: { message: string; error?: boolean }) {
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

function ProjectDetailsSkeleton() {
  return (
    <div className="space-y-6">
      <output className="sr-only">Loading project details...</output>

      <div aria-hidden="true" className="flex items-center gap-4">
        <Skeleton className="size-12 rounded-md" />

        <div className="space-y-2">
          <Skeleton className="h-7 w-48" />
          <Skeleton className="h-4 w-32" />
        </div>
      </div>

      <div aria-hidden="true" className="grid gap-4 lg:grid-cols-2">
        <Skeleton className="h-40 rounded-md" />
        <Skeleton className="h-72 rounded-md" />
      </div>
    </div>
  );
}

function ProjectDetails({ project, workspaceName }: { project: Project; workspaceName: string }) {
  const archived = project.archivedAt !== null;

  return (
    <div className="space-y-6">
      <header className="flex items-center gap-4">
        <div className="flex size-12 shrink-0 items-center justify-center rounded-md border bg-muted">
          {archived ? (
            <ArchiveIcon className="size-6 text-muted-foreground" />
          ) : (
            <FolderIcon className="size-6" />
          )}
        </div>

        <div className="min-w-0 space-y-1">
          <div className="flex flex-wrap items-center gap-3">
            <h1 className="text-2xl font-semibold tracking-tight wrap-break-word">
              {project.name}
            </h1>

            {archived && (
              <span className="inline-flex items-center gap-1.5 rounded-md border bg-muted px-2 py-1 text-xs font-medium text-muted-foreground">
                <ArchiveIcon className="size-3" />
                Archived
              </span>
            )}
          </div>

          <p className="text-sm wrap-break-word text-muted-foreground">
            {workspaceName} / {project.slug}
          </p>
        </div>
      </header>

      {archived && (
        <div className="flex items-start gap-3 rounded-md border bg-muted/40 p-4">
          <ArchiveIcon className="mt-0.5 size-5 shrink-0 text-muted-foreground" />

          <div className="space-y-1">
            <p className="text-sm font-medium">This project is archived.</p>

            <p className="text-sm text-muted-foreground">
              Project data is retained. The project is read-only until an owner or administrator
              restores it.
            </p>
          </div>
        </div>
      )}

      <div className="grid items-start gap-4 lg:grid-cols-2">
        <Card className="min-w-0 rounded-md">
          <CardHeader>
            <CardTitle>Description</CardTitle>
          </CardHeader>

          <CardContent>
            {project.description ? (
              <p className="text-sm leading-relaxed wrap-break-word whitespace-pre-wrap text-muted-foreground">
                {project.description}
              </p>
            ) : (
              <p className="text-sm text-muted-foreground">No description provided.</p>
            )}
          </CardContent>
        </Card>

        <Card className="min-w-0 rounded-md">
          <CardHeader>
            <CardTitle>Project information</CardTitle>
          </CardHeader>

          <CardContent>
            <dl className="grid gap-5 sm:grid-cols-2">
              <div className="min-w-0 space-y-1">
                <dt className="text-xs text-muted-foreground">Workspace</dt>

                <dd className="text-sm font-medium wrap-break-word">{workspaceName}</dd>
              </div>

              <div className="min-w-0 space-y-1">
                <dt className="text-xs text-muted-foreground">Slug</dt>

                <dd className="font-mono text-sm break-all">{project.slug}</dd>
              </div>

              <div className="min-w-0 space-y-1 sm:col-span-2">
                <dt className="text-xs text-muted-foreground">Project ID</dt>

                <dd className="font-mono text-xs break-all">{project.id}</dd>
              </div>

              <div className="min-w-0 space-y-1">
                <dt className="text-xs text-muted-foreground">Status</dt>

                <dd className="text-sm font-medium">{archived ? "Archived" : "Active"}</dd>
              </div>

              {project.archivedAt !== null && (
                <div className="min-w-0 space-y-1">
                  <dt className="text-xs text-muted-foreground">Archived at</dt>

                  <dd className="text-sm">
                    <time dateTime={project.archivedAt}>{formatDate(project.archivedAt)}</time>
                  </dd>
                </div>
              )}

              <div className="min-w-0 space-y-1">
                <dt className="text-xs text-muted-foreground">Created</dt>

                <dd className="text-sm">
                  <time dateTime={project.createdAt}>{formatDate(project.createdAt)}</time>
                </dd>
              </div>

              <div className="min-w-0 space-y-1">
                <dt className="text-xs text-muted-foreground">Last updated</dt>

                <dd className="text-sm">
                  <time dateTime={project.updatedAt}>{formatDate(project.updatedAt)}</time>
                </dd>
              </div>
            </dl>
          </CardContent>
        </Card>
      </div>
    </div>
  );
}

function ProjectDetailsScreen({ userId, workspaceId, projectId }: ProjectDetailsScreenProps) {
  const navigate = useNavigate();
  const queryClient = useQueryClient();

  const { client, connection } = useRealtime();
  const { status, workspaces } = useWorkspace();

  const connected = connection === State.Connected;

  const validRoute = isUUID(workspaceId) && isUUID(projectId);

  const workspace = workspaces.find((item) => item.id === workspaceId);

  const canDelete = workspace?.role === "owner";

  const canManageLifecycle = canDelete || workspace?.role === "admin";

  const canEdit = canManageLifecycle || workspace?.role === "member";

  const enabled =
    connected && status === "ready" && validRoute && Boolean(userId) && Boolean(workspace);

  const query = useQuery({
    queryKey: projectDetailQueryKey(userId, workspaceId, projectId),

    queryFn: () => {
      if (!isUUID(workspaceId) || !isUUID(projectId)) {
        throw new Error("Invalid project identifiers.");
      }

      return getProject(client, workspaceId, projectId);
    },

    enabled,

    staleTime: 0,
    gcTime: 0,

    retry: (failureCount, error) => {
      const code = getProjectErrorCode(error);

      if (code === 101 || code === 103 || code === 107 || code === 404) {
        return false;
      }

      return failureCount < 1;
    },
  });

  const deletion = useMutation({
    mutationFn: (input: DeleteProjectInput) => {
      if (client.state !== State.Connected) {
        throw new Error("Realtime connection unavailable.");
      }

      return deleteProject(client, input);
    },

    retry: false,

    networkMode: "always",

    onSuccess: (_result, input) => {
      void queryClient.invalidateQueries({
        queryKey: projectQueryKey(userId, input.workspaceId),
      });

      void queryClient.invalidateQueries({
        queryKey: environmentProjectQueryKey(userId, input.workspaceId, input.projectId),
      });

      toast.success("Project permanently deleted.");
    },

    onError: (error, input) => {
      void queryClient.invalidateQueries({
        queryKey: projectQueryKey(userId, input.workspaceId),
      });

      const code = getProjectErrorCode(error);

      if (code === undefined || code === 404) {
        toast.error("Project deletion could not be confirmed.");
      }
    },
  });

  const archived = typeof query.data?.archivedAt === "string";

  const handleDelete = (confirmationSlug: string) => {
    const project = query.data;

    if (
      !enabled ||
      !canDelete ||
      !project ||
      project.archivedAt === null ||
      query.isError ||
      query.isFetching ||
      deletion.isPending ||
      confirmationSlug !== project.slug
    ) {
      return;
    }

    deletion.mutate(
      {
        workspaceId: project.workspaceId,
        projectId: project.id,
        confirmationSlug,
      },
      {
        onSuccess: (result) => {
          void navigate(projectsPath(result.workspaceId, true), { replace: true });
        },
      },
    );
  };

  let content: ReactNode;

  if (!validRoute) {
    content = <ProjectDetailMessage message="This project could not be found." error />;
  } else if (!connected) {
    content = <ProjectDetailMessage message="Realtime connection unavailable." />;
  } else if (status === "error") {
    content = <ProjectDetailMessage message="Workspaces could not be loaded." error />;
  } else if (status === "loading" || !userId) {
    content = <ProjectDetailsSkeleton />;
  } else if (!workspace) {
    content = (
      <ProjectDetailMessage message="You do not have permission to access this workspace." error />
    );
  } else if (deletion.isPending && query.isError) {
    content = <ProjectDetailMessage message="Deleting project..." />;
  } else if (query.isError) {
    content = <ProjectDetailMessage message={projectErrorMessage(query.error)} error />;
  } else if (query.isPending || !query.data) {
    content = <ProjectDetailsSkeleton />;
  } else {
    content = (
      <>
        <ProjectDetails project={query.data} workspaceName={workspace.name} />

        {canManageLifecycle && (
          <SecretsPanel
            userId={userId}
            scope={{ workspaceId: query.data.workspaceId, projectId: query.data.id }}
            title="Project secrets"
            readOnly={query.data.archivedAt !== null}
            canDelete={canDelete}
          />
        )}

        <ProjectEnvironments
          userId={userId}
          project={query.data}
          canEdit={canEdit}
          canManageLifecycle={canManageLifecycle}
          canDelete={canDelete}
          refreshing={query.isFetching || deletion.isPending}
        />
      </>
    );
  }

  return (
    <section className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <Link
          to={projectsPath(workspace?.id, archived)}
          className="inline-flex items-center gap-2 rounded-sm text-sm font-medium text-muted-foreground transition-colors outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
        >
          <ArrowLeftIcon className="size-4" />

          {archived ? "Back to archived projects" : "Back to projects"}
        </Link>

        <div className="flex flex-wrap items-center gap-2">
          {enabled &&
            userId &&
            canEdit &&
            query.data &&
            query.data.archivedAt === null &&
            !query.isError && (
              <EditProjectDialog
                key={`${userId}:${workspaceId}:${projectId}`}
                userId={userId}
                project={query.data}
                refreshing={query.isFetching || deletion.isPending}
              />
            )}

          {enabled && userId && canManageLifecycle && query.data && !query.isError && (
            <ProjectLifecycleDialog
              key={`${userId}:${workspaceId}:${projectId}:lifecycle`}
              userId={userId}
              project={query.data}
              refreshing={query.isFetching || deletion.isPending}
            />
          )}

          {enabled &&
            canDelete &&
            query.data &&
            query.data.archivedAt !== null &&
            (!query.isError || deletion.isPending) && (
              <DeleteProjectDialog
                key={`${userId}:${workspaceId}:${projectId}:delete`}
                project={query.data}
                refreshing={query.isFetching || query.isError}
                pending={deletion.isPending}
                error={deletion.error}
                onConfirm={handleDelete}
                onReset={deletion.reset}
              />
            )}

          <Button
            variant="outline"
            size="sm"
            disabled={!enabled || query.isFetching || deletion.isPending}
            onClick={() => {
              void query.refetch();

              void queryClient.invalidateQueries({
                queryKey: environmentProjectQueryKey(userId, workspaceId, projectId),
              });

              void queryClient.invalidateQueries({
                queryKey: targetQueryKey(userId, workspaceId),
              });

              void queryClient.invalidateQueries({
                queryKey: secretQueryKey(userId, workspaceId),
              });
            }}
            className="rounded-md"
          >
            <RefreshCwIcon className={cn("size-4", query.isFetching && "animate-spin")} />
            Refresh
          </Button>
        </div>
      </div>

      {content}
    </section>
  );
}

export default function ProjectDetailsPage() {
  const params = useParams<{
    workspaceId: string;
    id: string;
  }>();

  const workspaceId = params.workspaceId?.toLowerCase();
  const projectId = params.id?.toLowerCase();

  const { data: identity } = useGetIdentity<Identity>();

  const userId = identity?.id;

  return (
    <ProjectDetailsScreen
      key={`${userId}:${workspaceId}:${projectId}`}
      userId={userId}
      workspaceId={workspaceId}
      projectId={projectId}
    />
  );
}
