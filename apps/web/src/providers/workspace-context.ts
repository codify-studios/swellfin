import { createContext, useContext } from "react";

import type { Workspace } from "@/lib/workspaces";

export type WorkspaceStatus = "loading" | "ready" | "offline" | "error";

export type WorkspaceContextValue = {
  workspaces: Workspace[];
  activeWorkspace: Workspace | null;
  status: WorkspaceStatus;
  selectWorkspace: (workspaceId: string) => void;
};

export const WorkspaceContext = createContext<WorkspaceContextValue | null>(null);

export function useWorkspace(): WorkspaceContextValue {
  const context = useContext(WorkspaceContext);

  if (context === null) {
    throw new Error("useWorkspace must be used within a WorkspaceProvider.");
  }

  return context;
}
