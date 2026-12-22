import type { Centrifuge } from "centrifuge";

export type WorkspaceRole = "owner" | "admin" | "member" | "viewer";

export type Workspace = {
  id: string;
  name: string;
  slug: string;
  role: WorkspaceRole;
};

type WorkspaceListResponse = {
  workspaces: Workspace[];
};

function isWorkspace(value: unknown): value is Workspace {
  return (
    typeof value === "object" &&
    value !== null &&
    "id" in value &&
    typeof value.id === "string" &&
    "name" in value &&
    typeof value.name === "string" &&
    "slug" in value &&
    typeof value.slug === "string" &&
    "role" in value &&
    (value.role === "owner" ||
      value.role === "admin" ||
      value.role === "member" ||
      value.role === "viewer")
  );
}

function isWorkspaceListResponse(value: unknown): value is WorkspaceListResponse {
  return (
    typeof value === "object" &&
    value !== null &&
    "workspaces" in value &&
    Array.isArray(value.workspaces) &&
    value.workspaces.every(isWorkspace)
  );
}

export async function listWorkspaces(client: Centrifuge): Promise<Workspace[]> {
  const result = await client.rpc("workspace.list", {});

  const data: unknown = result.data;

  if (!isWorkspaceListResponse(data)) {
    throw new Error("Invalid workspace response.");
  }

  return data.workspaces;
}
