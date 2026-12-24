import type { Centrifuge } from "centrifuge";

export type TargetProvider = "docker" | "podman";

export type TargetProviderDefinition = {
  id: TargetProvider;
  name: string;
  description: string;
};

export type DeploymentTarget = {
  id: string;
  workspaceId: string;
  name: string;
  slug: string;
  description: string;
  provider: TargetProvider;
  createdAt: string;
  updatedAt: string;
  archivedAt: string | null;
};

export type TargetMetadata = {
  name: string;
  slug: string;
  description: string;
};

export type CreateTargetInput = TargetMetadata & {
  workspaceId: string;
  provider: TargetProvider;
};

export type TargetLifecycleInput = {
  workspaceId: string;
  targetId: string;
};

export type UpdateTargetInput = TargetLifecycleInput & TargetMetadata;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function isTargetProvider(value: unknown): value is TargetProvider {
  return value === "docker" || value === "podman";
}

function isDate(value: unknown): value is string {
  return typeof value === "string" && !Number.isNaN(Date.parse(value));
}

function isDeploymentTarget(value: unknown): value is DeploymentTarget {
  return (
    isRecord(value) &&
    typeof value.id === "string" &&
    value.id.length > 0 &&
    typeof value.workspaceId === "string" &&
    typeof value.name === "string" &&
    typeof value.slug === "string" &&
    typeof value.description === "string" &&
    isTargetProvider(value.provider) &&
    isDate(value.createdAt) &&
    isDate(value.updatedAt) &&
    (value.archivedAt === null || isDate(value.archivedAt))
  );
}

function parseTarget(
  value: unknown,
  workspaceId: string,
  targetId?: string,
  archived?: boolean,
): DeploymentTarget {
  if (
    !isDeploymentTarget(value) ||
    value.workspaceId !== workspaceId ||
    (targetId !== undefined && value.id !== targetId) ||
    (archived !== undefined && (value.archivedAt !== null) !== archived)
  ) {
    throw new Error("Invalid deployment target response.");
  }

  return value;
}

function isProviderDefinition(value: unknown): value is TargetProviderDefinition {
  return (
    isRecord(value) &&
    isTargetProvider(value.id) &&
    typeof value.name === "string" &&
    typeof value.description === "string"
  );
}

export function targetProviderLabel(provider: TargetProvider): string {
  return provider === "docker" ? "Docker Engine" : "Podman";
}

export function targetQueryKey(userId: string | undefined, workspaceId: string | undefined) {
  return ["swellfin", "targets", userId, workspaceId] as const;
}

export function targetListQueryKey(
  userId: string | undefined,
  workspaceId: string | undefined,
  archived = false,
) {
  return [
    ...targetQueryKey(userId, workspaceId),
    "list",
    archived ? "archived" : "active",
  ] as const;
}

export function targetProvidersQueryKey(
  userId: string | undefined,
  workspaceId: string | undefined,
) {
  return [...targetQueryKey(userId, workspaceId), "providers"] as const;
}

export function targetDetailQueryKey(
  userId: string | undefined,
  workspaceId: string | undefined,
  targetId: string | undefined,
) {
  return [...targetQueryKey(userId, workspaceId), "detail", targetId] as const;
}

export function getTargetErrorCode(error: unknown): number | undefined {
  if (isRecord(error) && typeof error.code === "number") {
    return error.code;
  }

  return undefined;
}

export function retryTargetQuery(failureCount: number, error: unknown): boolean {
  const code = getTargetErrorCode(error);

  return code !== 101 && code !== 103 && code !== 107 && code !== 404 && failureCount < 1;
}

export async function listTargetProviders(
  client: Centrifuge,
  workspaceId: string,
): Promise<TargetProviderDefinition[]> {
  const response = await client.rpc("target.providers", { workspaceId });
  const data: unknown = response.data;

  if (!isRecord(data) || !Array.isArray(data.providers)) {
    throw new Error("Invalid target provider catalog.");
  }

  const records: unknown[] = data.providers;

  return records.map((record) => {
    if (!isProviderDefinition(record)) {
      throw new Error("Invalid target provider.");
    }

    return record;
  });
}

export async function listTargets(
  client: Centrifuge,
  workspaceId: string,
  archived = false,
): Promise<DeploymentTarget[]> {
  const response = await client.rpc("target.list", { workspaceId, archived });
  const data: unknown = response.data;

  if (!isRecord(data) || !Array.isArray(data.targets)) {
    throw new Error("Invalid deployment targets response.");
  }

  const records: unknown[] = data.targets;

  return records.map((record) => parseTarget(record, workspaceId, undefined, archived));
}

export async function getTarget(
  client: Centrifuge,
  input: TargetLifecycleInput,
): Promise<DeploymentTarget> {
  const response = await client.rpc("target.get", input);

  return parseTarget(response.data, input.workspaceId, input.targetId);
}

export async function createTarget(
  client: Centrifuge,
  input: CreateTargetInput,
): Promise<DeploymentTarget> {
  const response = await client.rpc("target.create", input);
  const target = parseTarget(response.data, input.workspaceId, undefined, false);

  if (target.provider !== input.provider) {
    throw new Error("Unexpected deployment target provider.");
  }

  return target;
}

export async function updateTarget(
  client: Centrifuge,
  input: UpdateTargetInput,
): Promise<DeploymentTarget> {
  // Explicitly omit provider and other response-only fields.
  const response = await client.rpc("target.update", {
    workspaceId: input.workspaceId,
    targetId: input.targetId,
    name: input.name,
    slug: input.slug,
    description: input.description,
  });

  return parseTarget(response.data, input.workspaceId, input.targetId, false);
}

async function changeTargetLifecycle(
  client: Centrifuge,
  input: TargetLifecycleInput,
  archived: boolean,
): Promise<DeploymentTarget> {
  const response = await client.rpc(archived ? "target.archive" : "target.restore", {
    workspaceId: input.workspaceId,
    targetId: input.targetId,
  });

  return parseTarget(response.data, input.workspaceId, input.targetId, archived);
}

export function archiveTarget(
  client: Centrifuge,
  input: TargetLifecycleInput,
): Promise<DeploymentTarget> {
  return changeTargetLifecycle(client, input, true);
}

export function restoreTarget(
  client: Centrifuge,
  input: TargetLifecycleInput,
): Promise<DeploymentTarget> {
  return changeTargetLifecycle(client, input, false);
}
