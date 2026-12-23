import type { Centrifuge } from "centrifuge";

export type Environment = {
  id: string;
  workspaceId: string;
  projectId: string;
  deploymentTargetId: string | null;
  name: string;
  slug: string;
  description: string;
  createdAt: string;
  updatedAt: string;
  archivedAt: string | null;
};

export type EnvironmentScope = {
  workspaceId: string;
  projectId: string;
};

export type CreateEnvironmentInput = EnvironmentScope & {
  name: string;
  slug: string;
  description: string;
};

export type UpdateEnvironmentInput = CreateEnvironmentInput & {
  environmentId: string;
};

export type EnvironmentLifecycleInput = EnvironmentScope & {
  environmentId: string;
};

export type BindEnvironmentTargetInput = EnvironmentLifecycleInput & {
  targetId: string;
};

export type DeleteEnvironmentInput = EnvironmentLifecycleInput & {
  confirmationSlug: string;
};

export type DeleteEnvironmentResult = EnvironmentLifecycleInput;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isEnvironment(value: unknown): value is Environment {
  return (
    isRecord(value) &&
    typeof value.id === "string" &&
    typeof value.workspaceId === "string" &&
    typeof value.projectId === "string" &&
    (value.deploymentTargetId === null || typeof value.deploymentTargetId === "string") &&
    typeof value.name === "string" &&
    typeof value.slug === "string" &&
    typeof value.description === "string" &&
    typeof value.createdAt === "string" &&
    typeof value.updatedAt === "string" &&
    (value.archivedAt === null ||
      (typeof value.archivedAt === "string" && !Number.isNaN(Date.parse(value.archivedAt))))
  );
}

function parseEnvironment(
  value: unknown,
  scope: EnvironmentScope,
  environmentId?: string,
  archived?: boolean,
): Environment {
  if (
    !isEnvironment(value) ||
    value.workspaceId !== scope.workspaceId ||
    value.projectId !== scope.projectId
  ) {
    throw new Error("Invalid environment response.");
  }

  if (environmentId !== undefined && value.id !== environmentId) {
    throw new Error("Unexpected environment identifier.");
  }

  if (archived !== undefined && (value.archivedAt !== null) !== archived) {
    throw new Error("Unexpected environment archival state.");
  }

  return value;
}

export function environmentQueryKey(userId: string | undefined, workspaceId: string | undefined) {
  return ["swellfin", "environments", userId, workspaceId] as const;
}

export function environmentProjectQueryKey(
  userId: string | undefined,
  workspaceId: string | undefined,
  projectId: string | undefined,
) {
  return [...environmentQueryKey(userId, workspaceId), projectId] as const;
}

export function environmentListQueryKey(
  userId: string | undefined,
  workspaceId: string | undefined,
  projectId: string | undefined,
  archived = false,
) {
  return [
    ...environmentProjectQueryKey(userId, workspaceId, projectId),
    "list",
    archived ? "archived" : "active",
  ] as const;
}

export function environmentDetailQueryKey(
  userId: string | undefined,
  workspaceId: string | undefined,
  projectId: string | undefined,
  environmentId: string | undefined,
) {
  return [
    ...environmentProjectQueryKey(userId, workspaceId, projectId),
    "detail",
    environmentId,
  ] as const;
}

export function getEnvironmentErrorCode(error: unknown): number | undefined {
  if (isRecord(error) && typeof error.code === "number") {
    return error.code;
  }

  return undefined;
}

export async function listEnvironments(
  client: Centrifuge,
  workspaceId: string,
  projectId: string,
  archived = false,
): Promise<Environment[]> {
  const scope = {
    workspaceId,
    projectId,
  };

  const response = await client.rpc("environment.list", {
    ...scope,
    archived,
  });

  const data: unknown = response.data;

  if (!isRecord(data) || !Array.isArray(data.environments)) {
    throw new Error("Invalid environments response.");
  }

  const records: unknown[] = data.environments;

  return records.map((record) => parseEnvironment(record, scope, undefined, archived));
}

export async function getEnvironment(
  client: Centrifuge,
  workspaceId: string,
  projectId: string,
  environmentId: string,
): Promise<Environment> {
  const scope = {
    workspaceId,
    projectId,
  };

  const response = await client.rpc("environment.get", {
    ...scope,
    environmentId,
  });

  return parseEnvironment(response.data, scope, environmentId);
}

export async function createEnvironment(
  client: Centrifuge,
  input: CreateEnvironmentInput,
): Promise<Environment> {
  const response = await client.rpc("environment.create", input);

  return parseEnvironment(response.data, input, undefined, false);
}

export async function updateEnvironment(
  client: Centrifuge,
  input: UpdateEnvironmentInput,
): Promise<Environment> {
  const response = await client.rpc("environment.update", input);

  return parseEnvironment(response.data, input, input.environmentId, false);
}

async function changeEnvironmentLifecycle(
  client: Centrifuge,
  input: EnvironmentLifecycleInput,
  archived: boolean,
): Promise<Environment> {
  const method = archived ? "environment.archive" : "environment.restore";

  const response = await client.rpc(method, {
    workspaceId: input.workspaceId,
    projectId: input.projectId,
    environmentId: input.environmentId,
  });

  return parseEnvironment(response.data, input, input.environmentId, archived);
}

export function archiveEnvironment(
  client: Centrifuge,
  input: EnvironmentLifecycleInput,
): Promise<Environment> {
  return changeEnvironmentLifecycle(client, input, true);
}

export function restoreEnvironment(
  client: Centrifuge,
  input: EnvironmentLifecycleInput,
): Promise<Environment> {
  return changeEnvironmentLifecycle(client, input, false);
}

export async function deleteEnvironment(
  client: Centrifuge,
  input: DeleteEnvironmentInput,
): Promise<DeleteEnvironmentResult> {
  const response = await client.rpc("environment.delete", {
    workspaceId: input.workspaceId,
    projectId: input.projectId,
    environmentId: input.environmentId,
    confirmationSlug: input.confirmationSlug,
  });

  const data: unknown = response.data;

  if (
    !isRecord(data) ||
    data.workspaceId !== input.workspaceId ||
    data.projectId !== input.projectId ||
    data.environmentId !== input.environmentId
  ) {
    throw new Error("Invalid environment deletion response.");
  }

  return {
    workspaceId: input.workspaceId,
    projectId: input.projectId,
    environmentId: input.environmentId,
  };
}

export async function bindEnvironmentTarget(
  client: Centrifuge,
  input: BindEnvironmentTargetInput,
): Promise<Environment> {
  const response = await client.rpc("environment.bindTarget", {
    workspaceId: input.workspaceId,
    projectId: input.projectId,
    environmentId: input.environmentId,
    targetId: input.targetId,
  });

  const result = parseEnvironment(response.data, input, input.environmentId, false);

  if (result.deploymentTargetId !== input.targetId) {
    throw new Error("Unexpected environment target assignment.");
  }

  return result;
}

export async function unbindEnvironmentTarget(
  client: Centrifuge,
  input: EnvironmentLifecycleInput,
): Promise<Environment> {
  const response = await client.rpc("environment.unbindTarget", {
    workspaceId: input.workspaceId,
    projectId: input.projectId,
    environmentId: input.environmentId,
  });

  const result = parseEnvironment(response.data, input, input.environmentId, false);

  if (result.deploymentTargetId !== null) {
    throw new Error("Unexpected environment target assignment.");
  }

  return result;
}
