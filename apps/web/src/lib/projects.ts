import type { Centrifuge } from "centrifuge";

export type Project = {
  id: string;
  workspaceId: string;
  name: string;
  slug: string;
  description: string;
  createdAt: string;
  updatedAt: string;
  archivedAt: string | null;
};

export type CreateProjectInput = {
  workspaceId: string;
  name: string;
  slug: string;
  description: string;
};

export type UpdateProjectInput = CreateProjectInput & {
  projectId: string;
};

export type ProjectLifecycleInput = {
  workspaceId: string;
  projectId: string;
};

export type DeleteProjectInput = ProjectLifecycleInput & {
  confirmationSlug: string;
};

export type DeleteProjectResult = {
  workspaceId: string;
  projectId: string;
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
    typeof value.updatedAt === "string" &&
    (value.archivedAt === null ||
      (typeof value.archivedAt === "string" && !Number.isNaN(Date.parse(value.archivedAt))))
  );
}

export function projectQueryKey(userId: string | undefined, workspaceId: string | undefined) {
  return ["swellfin", "projects", userId, workspaceId] as const;
}

export function projectListQueryKey(
  userId: string | undefined,
  workspaceId: string | undefined,
  archived = false,
) {
  const key = projectQueryKey(userId, workspaceId);

  return archived ? ([...key, "archived"] as const) : key;
}

export function projectDetailQueryKey(
  userId: string | undefined,
  workspaceId: string | undefined,
  projectId: string | undefined,
) {
  return [...projectQueryKey(userId, workspaceId), "detail", projectId] as const;
}

export function projectsPath(workspaceId?: string, archived = false): string {
  const params = new URLSearchParams();

  if (workspaceId) {
    params.set("workspaceId", workspaceId);
  }

  if (archived) {
    params.set("archived", "true");
  }

  const query = params.toString();

  return query ? `/projects?${query}` : "/projects";
}

export function projectPath(workspaceId: string, projectId: string): string {
  return `/projects/${encodeURIComponent(workspaceId)}/${encodeURIComponent(projectId)}`;
}

export function getProjectErrorCode(error: unknown): number | undefined {
  if (isRecord(error) && typeof error.code === "number") {
    return error.code;
  }

  return undefined;
}

export async function listProjects(
  client: Centrifuge,
  workspaceId: string,
  archived = false,
): Promise<Project[]> {
  const response = await client.rpc("project.list", {
    workspaceId,
    archived,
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

  if (records.some((project) => (project.archivedAt !== null) !== archived)) {
    throw new Error("Unexpected project archival state.");
  }

  return records;
}

export async function getProject(
  client: Centrifuge,
  workspaceId: string,
  projectId: string,
): Promise<Project> {
  const response = await client.rpc("project.get", {
    workspaceId,
    projectId,
  });

  const data: unknown = response.data;

  if (!isProject(data) || data.workspaceId !== workspaceId || data.id !== projectId) {
    throw new Error("Invalid project response.");
  }

  return data;
}

export async function createProject(
  client: Centrifuge,
  input: CreateProjectInput,
): Promise<Project> {
  const response = await client.rpc("project.create", input);

  const data: unknown = response.data;

  if (!isProject(data) || data.workspaceId !== input.workspaceId || data.archivedAt !== null) {
    throw new Error("Invalid project response.");
  }

  return data;
}

export async function updateProject(
  client: Centrifuge,
  input: UpdateProjectInput,
): Promise<Project> {
  const response = await client.rpc("project.update", input);

  const data: unknown = response.data;

  if (
    !isProject(data) ||
    data.workspaceId !== input.workspaceId ||
    data.id !== input.projectId ||
    data.archivedAt !== null
  ) {
    throw new Error("Invalid project response.");
  }

  return data;
}

async function changeProjectLifecycle(
  client: Centrifuge,
  input: ProjectLifecycleInput,
  archived: boolean,
): Promise<Project> {
  const method = archived ? "project.archive" : "project.restore";

  const response = await client.rpc(method, {
    workspaceId: input.workspaceId,
    projectId: input.projectId,
  });

  const data: unknown = response.data;

  if (
    !isProject(data) ||
    data.workspaceId !== input.workspaceId ||
    data.id !== input.projectId ||
    (data.archivedAt !== null) !== archived
  ) {
    throw new Error("Invalid project lifecycle response.");
  }

  return data;
}

export function archiveProject(client: Centrifuge, input: ProjectLifecycleInput): Promise<Project> {
  return changeProjectLifecycle(client, input, true);
}

export function restoreProject(client: Centrifuge, input: ProjectLifecycleInput): Promise<Project> {
  return changeProjectLifecycle(client, input, false);
}

export async function deleteProject(
  client: Centrifuge,
  input: DeleteProjectInput,
): Promise<DeleteProjectResult> {
  const response = await client.rpc("project.delete", {
    workspaceId: input.workspaceId,
    projectId: input.projectId,
    confirmationSlug: input.confirmationSlug,
  });

  const data: unknown = response.data;

  if (
    !isRecord(data) ||
    data.workspaceId !== input.workspaceId ||
    data.projectId !== input.projectId
  ) {
    throw new Error("Invalid project deletion response.");
  }

  return {
    workspaceId: input.workspaceId,
    projectId: input.projectId,
  };
}
