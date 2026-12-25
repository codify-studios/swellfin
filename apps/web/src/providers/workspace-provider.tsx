import { useGetIdentity } from "@refinedev/core";
import { useQuery } from "@tanstack/react-query";
import { State } from "centrifuge";
import { useCallback, useMemo, useState, type ReactNode } from "react";
import { useMatch, useNavigate, useSearchParams } from "react-router";

import { useSecretEvents } from "@/hooks/use-secret-events";
import { useWorkspaceEvents } from "@/hooks/use-workspace-events";
import type { Identity } from "@/lib/auth";
import { projectsPath } from "@/lib/projects";
import { canManageSecrets, secretsPath } from "@/lib/secrets";
import { listWorkspaces, type Workspace } from "@/lib/workspaces";
import { useRealtime } from "@/providers/realtime-context";
import { SecretAccessContext } from "@/providers/secret-access-context";
import { WorkspaceContext, type WorkspaceStatus } from "@/providers/workspace-context";

type WorkspaceProviderProps = {
  children: ReactNode;
};

type WorkspaceSelection = {
  userId: string;
  workspaceId: string;
};

const EMPTY_WORKSPACES: Workspace[] = [];

export function WorkspaceProvider({ children }: WorkspaceProviderProps) {
  const { client, connection } = useRealtime();

  const navigate = useNavigate();

  const detailRoute = useMatch("/projects/:workspaceId/:id");
  const listRoute = useMatch("/projects");
  const secretRoute = useMatch("/secrets");

  const [searchParams] = useSearchParams();

  const isProjectDetail = detailRoute !== null;
  const isProjectList = listRoute !== null;
  const isSecretList = secretRoute !== null;

  const detailWorkspaceId = detailRoute?.params.workspaceId?.toLowerCase();

  const routeWorkspaceId =
    detailWorkspaceId ??
    (isProjectList || isSecretList ? searchParams.get("workspaceId")?.toLowerCase() : undefined);

  const { data: identity, isError: identityError } = useGetIdentity<Identity>();

  const userId = identity?.id;

  const [selection, setSelection] = useState<WorkspaceSelection | null>(null);

  const query = useQuery({
    queryKey: ["swellfin", "workspaces", userId],
    queryFn: () => listWorkspaces(client),
    enabled: Boolean(userId) && connection === State.Connected,
    staleTime: 0,
    gcTime: 0,
    retry: 1,
  });

  let status: WorkspaceStatus = "ready";

  if (identityError || query.isError) {
    status = "error";
  } else if (connection !== State.Connected) {
    status = "offline";
  } else if (!userId || query.isPending) {
    status = "loading";
  }

  const workspaces = status === "ready" ? (query.data ?? EMPTY_WORKSPACES) : EMPTY_WORKSPACES;

  const selectedId = selection && selection.userId === userId ? selection.workspaceId : undefined;

  const routeWorkspace = workspaces.find((workspace) => workspace.id === routeWorkspaceId);

  const selectedWorkspace = workspaces.find((workspace) => workspace.id === selectedId);

  const activeWorkspace =
    isProjectDetail || (isSecretList && routeWorkspaceId !== undefined)
      ? (routeWorkspace ?? null)
      : (routeWorkspace ?? selectedWorkspace ?? workspaces[0] ?? null);

  useWorkspaceEvents({
    client,
    userId,
    workspaceId: activeWorkspace?.id,
    enabled: status === "ready",
  });

  const secretAccess = useSecretEvents({
    client,
    userId,
    workspaceId: activeWorkspace?.id,
    enabled: status === "ready" && canManageSecrets(activeWorkspace?.role),
  });

  const selectWorkspace = useCallback(
    (workspaceId: string) => {
      if (!userId || !workspaces.some((workspace) => workspace.id === workspaceId)) {
        return;
      }

      setSelection({
        userId,
        workspaceId,
      });

      if (isProjectList || (isProjectDetail && detailWorkspaceId !== workspaceId)) {
        void navigate(projectsPath(workspaceId));
      } else if (isSecretList) {
        void navigate(secretsPath(workspaceId));
      }
    },
    [userId, workspaces, isProjectList, isProjectDetail, isSecretList, detailWorkspaceId, navigate],
  );

  const value = useMemo(
    () => ({
      workspaces,
      activeWorkspace,
      status,
      selectWorkspace,
    }),
    [workspaces, activeWorkspace, status, selectWorkspace],
  );

  return (
    <WorkspaceContext.Provider value={value}>
      <SecretAccessContext.Provider value={secretAccess}>{children}</SecretAccessContext.Provider>
    </WorkspaceContext.Provider>
  );
}
