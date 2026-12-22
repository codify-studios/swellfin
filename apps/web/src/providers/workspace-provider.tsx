import { useGetIdentity } from "@refinedev/core";
import { useQuery } from "@tanstack/react-query";
import { State } from "centrifuge";
import { useCallback, useMemo, useState, type ReactNode } from "react";

import { useWorkspaceEvents } from "@/hooks/use-workspace-events";
import type { Identity } from "@/lib/auth";
import { listWorkspaces, type Workspace } from "@/lib/workspaces";
import { useRealtime } from "@/providers/realtime-context";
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

  const activeWorkspace =
    workspaces.find((workspace) => workspace.id === selectedId) ?? workspaces[0] ?? null;

  useWorkspaceEvents({
    client,
    userId,
    workspaceId: activeWorkspace?.id,
    enabled: status === "ready",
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
    },
    [userId, workspaces],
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

  return <WorkspaceContext.Provider value={value}>{children}</WorkspaceContext.Provider>;
}
