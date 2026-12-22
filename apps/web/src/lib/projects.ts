import type { Centrifuge } from "centrifuge";

export type Project = {
  id: string;
  workspaceId: string;
  name: string;
  slug: string;
  description: string;
  createdAt: string;
  updatedAt: string;
};

export type CreateProjectInput = {
  workspaceId: string;
  name: string;
  slug: string;
  description: string;
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isProject(value: unknown): value is Project {
  return (
    isRecord(value) &&
    typeof value.id === "string" &&
    typeof value.workspaceId === "string" &&
    typeof value.name === "string" &&
    typeof value.slug === "string" &&
    typeof value.description === "string" &&
    typeof value.createdAt === "string" &&
    typeof value.updatedAt === "string"
  );
}

export function projectQueryKey(userId: string | undefined, workspaceId: string | undefined) {
  return ["swellfin", "projects", userId, workspaceId] as const;
}

export async function listProjects(client: Centrifuge, workspaceId: string): Promise<Project[]> {
  const response = await client.rpc("project.list", {
    workspaceId,
  });

  const data: unknown = response.data;

  if (!isRecord(data) || !Array.isArray(data.projects)) {
    throw new Error("Invalid projects response.");
  }

  const records: unknown[] = data.projects;

  if (!records.every(isProject)) {
    throw new Error("Invalid project data.");
  }

  if (records.some((project) => project.workspaceId !== workspaceId)) {
    throw new Error("Unexpected project workspace.");
  }

  return records;
}

export async function createProject(
  client: Centrifuge,
  input: CreateProjectInput,
): Promise<Project> {
  const response = await client.rpc("project.create", input);

  const data: unknown = response.data;

  if (!isProject(data) || data.workspaceId !== input.workspaceId) {
    throw new Error("Invalid project response.");
  }

  return data;
}
