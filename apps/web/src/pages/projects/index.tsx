import { useGetIdentity } from "@refinedev/core";
import { useQuery } from "@tanstack/react-query";
import { State } from "centrifuge";
import { ArrowRightIcon, FolderIcon, RefreshCwIcon } from "lucide-react";
import { Link } from "react-router";

import { CreateProjectDialog } from "@/components/projects/create-project-dialog";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import type { Identity } from "@/lib/auth";
import { listProjects, projectPath, projectQueryKey } from "@/lib/projects";
import { useRealtime } from "@/providers/realtime-context";
import { useWorkspace } from "@/providers/workspace-context";

export default function ProjectsPage() {
  const { data: identity } = useGetIdentity<Identity>();
  const { client, connection } = useRealtime();
  const { activeWorkspace, status } = useWorkspace();

  const userId = identity?.id;
  const workspaceId = activeWorkspace?.id;

  const connected = connection === State.Connected;
  const canCreate =
    activeWorkspace?.role === "owner" ||
    activeWorkspace?.role === "admin" ||
    activeWorkspace?.role === "member";

  const query = useQuery({
    queryKey: projectQueryKey(userId, workspaceId),

    queryFn: () => {
      if (!workspaceId) {
        throw new Error("No workspace selected.");
      }

      return listProjects(client, workspaceId);
    },

    enabled: connected && status === "ready" && Boolean(userId) && Boolean(workspaceId),

    staleTime: 0,
    gcTime: 0,
    retry: 1,
  });

  return (
    <section className="space-y-6">
      <header className="flex items-center justify-between gap-4">
        <div className="space-y-1">
          <h1 className="text-2xl font-semibold tracking-tight">Projects</h1>

          {activeWorkspace && (
            <p className="text-sm text-muted-foreground">{activeWorkspace.name}</p>
          )}
        </div>

        <div className="flex items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            disabled={
              !connected || !workspaceId || !userId || status !== "ready" || query.isFetching
            }
            onClick={() => {
              void query.refetch();
            }}
            className="rounded-md"
          >
            <RefreshCwIcon className="size-4" />
            Refresh
          </Button>

          {canCreate && connected && status === "ready" && userId && activeWorkspace && (
            <CreateProjectDialog
              key={`${userId}:${activeWorkspace.id}`}
              userId={userId}
              workspaceId={activeWorkspace.id}
              workspaceName={activeWorkspace.name}
            />
          )}
        </div>
      </header>

      {!connected ? (
        <Card className="rounded-md">
          <CardContent className="py-8 text-sm text-muted-foreground">
            Realtime connection unavailable.
          </CardContent>
        </Card>
      ) : status === "error" ? (
        <Card className="rounded-md">
          <CardContent className="py-8 text-sm text-destructive">
            Workspaces could not be loaded.
          </CardContent>
        </Card>
      ) : status === "loading" || !userId ? (
        <Card className="rounded-md">
          <CardContent className="py-8 text-sm text-muted-foreground">
            Loading workspace...
          </CardContent>
        </Card>
      ) : !activeWorkspace ? (
        <Card className="rounded-md">
          <CardContent className="py-8 text-sm text-muted-foreground">
            No workspace selected.
          </CardContent>
        </Card>
      ) : query.isPending ? (
        <Card className="rounded-md">
          <CardContent className="py-8 text-sm text-muted-foreground">
            Loading projects...
          </CardContent>
        </Card>
      ) : query.isError ? (
        <Card className="rounded-md">
          <CardContent className="py-8 text-sm text-destructive">
            Projects could not be loaded.
          </CardContent>
        </Card>
      ) : query.data.length === 0 ? (
        <Card className="rounded-md border-dashed">
          <CardContent className="flex flex-col items-center gap-3 py-16 text-center">
            <div className="flex size-12 items-center justify-center rounded-md border bg-muted">
              <FolderIcon className="size-6 text-muted-foreground" />
            </div>

            <h2 className="font-medium">No projects yet</h2>

            <p className="text-sm text-muted-foreground">
              This workspace does not contain any projects.
            </p>
          </CardContent>
        </Card>
      ) : (
        <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
          {query.data.map((project) => (
            <Link
              key={project.id}
              to={projectPath(project.workspaceId, project.id)}
              aria-label={`Open project ${project.name}`}
              className="group block rounded-md outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              <Card className="h-full rounded-md transition-colors group-hover:border-foreground/30">
                <CardHeader>
                  <div className="flex items-start gap-3">
                    <div className="flex size-10 shrink-0 items-center justify-center rounded-md border bg-muted">
                      <FolderIcon className="size-5" />
                    </div>

                    <div className="min-w-0 flex-1 space-y-1">
                      <CardTitle className="truncate">{project.name}</CardTitle>

                      <CardDescription className="truncate">{project.slug}</CardDescription>
                    </div>

                    <ArrowRightIcon className="size-4 shrink-0 text-muted-foreground transition-colors group-hover:text-foreground" />
                  </div>
                </CardHeader>

                {project.description && (
                  <CardContent>
                    <p className="line-clamp-3 text-sm text-muted-foreground">
                      {project.description}
                    </p>
                  </CardContent>
                )}
              </Card>
            </Link>
          ))}
        </div>
      )}
    </section>
  );
}
