import { State, type Centrifuge } from "centrifuge";

import type { WorkspaceRole } from "@/lib/workspaces";

export const MAX_SECRET_BYTES = 64 * 1024;
export const SECRET_NAME_PATTERN = /^[A-Z_][A-Z0-9_]{0,127}$/;

export type SecretScope = {
  workspaceId: string;
  projectId?: string;
  environmentId?: string;
};

export type SecretMetadata = {
  id: string;
  workspaceId: string;
  projectId: string | null;
  environmentId: string | null;
  scope: "workspace" | "project" | "environment";
  name: string;
  latestVersion: number;
  createdAt: string;
  updatedAt: string;
  disabledAt: string | null;
};

export type SecretVersion = {
  id: string;
  version: number;
  createdAt: string;
};

export type SecretAction =
  | { kind: "create" }
  | { kind: "replace" | "enable" | "disable" | "delete" | "versions"; secret: SecretMetadata };

export function canManageSecrets(role: WorkspaceRole | undefined): boolean {
  return role === "owner" || role === "admin";
}

export function secretQueryKey(userId: string | undefined, workspaceId: string | undefined) {
  return ["swellfin", "secrets", userId, workspaceId] as const;
}

export function secretScopeQueryKey(userId: string, scope: SecretScope) {
  return [
    ...secretQueryKey(userId, scope.workspaceId),
    scope.projectId ?? null,
    scope.environmentId ?? null,
  ] as const;
}

export function secretListQueryKey(userId: string, scope: SecretScope) {
  return [...secretScopeQueryKey(userId, scope), "list"] as const;
}

export function secretVersionsQueryKey(userId: string, scope: SecretScope, secretId: string) {
  return [...secretScopeQueryKey(userId, scope), "versions", secretId] as const;
}

export function secretsPath(workspaceId: string | undefined): string {
  return workspaceId ? `/secrets?workspaceId=${encodeURIComponent(workspaceId)}` : "/secrets";
}

export function secretChannel(workspaceId: string): string {
  return `workspace-secrets:${workspaceId}`;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function isSecretChanged(value: unknown): boolean {
  return isRecord(value) && Object.keys(value).length === 1 && value.type === "secret.changed";
}

export function getSecretErrorCode(error: unknown): number | undefined {
  return isRecord(error) && typeof error.code === "number" ? error.code : undefined;
}

export function isSecretAccessError(error: unknown): boolean {
  const code = getSecretErrorCode(error);
  return code === 101 || code === 103;
}

export function secretErrorMessage(error: unknown): string {
  switch (getSecretErrorCode(error)) {
    case 101:
      return "Your session is no longer valid. Please sign in again.";
    case 103:
      return "You do not have permission to manage these secrets.";
    case 107:
      return "The secret request is invalid. Check the name, value or confirmation.";
    case 404:
      return "The secret or its scope no longer exists. Refresh before retrying.";
    case 409:
      return "The name is already in use, or the secret or its scope is in a conflicting state. Refresh before retrying.";
    case 503:
      return "Secret encryption is unavailable. Contact your platform administrator.";
    default:
      return "The secret operation could not be confirmed. Refresh before retrying.";
  }
}

class SecretRPCError extends Error {
  readonly code: number | undefined;

  constructor(code?: number) {
    super("Secret operation failed.");
    this.name = "SecretRPCError";
    this.code = code;
  }
}

// Never retain or propagate raw transport errors or response bodies.
async function secretRPC(
  client: Centrifuge,
  method: string,
  data: Record<string, unknown>,
): Promise<unknown> {
  if (client.state !== State.Connected) {
    throw new SecretRPCError();
  }

  try {
    const reply = await client.rpc(method, data);
    return reply.data;
  } catch (error) {
    throw new SecretRPCError(getSecretErrorCode(error));
  }
}

function isDate(value: unknown): value is string {
  return typeof value === "string" && !Number.isNaN(Date.parse(value));
}

function isPositiveInteger(value: unknown): value is number {
  return typeof value === "number" && Number.isSafeInteger(value) && value > 0;
}

function parseSecret(value: unknown, scope: SecretScope, secretId?: string): SecretMetadata {
  const expectedScope = scope.environmentId
    ? "environment"
    : scope.projectId
      ? "project"
      : "workspace";

  if (
    !isRecord(value) ||
    Object.keys(value).length !== 10 ||
    typeof value.id !== "string" ||
    value.id.length === 0 ||
    (secretId !== undefined && value.id !== secretId) ||
    value.workspaceId !== scope.workspaceId ||
    value.projectId !== (scope.projectId ?? null) ||
    value.environmentId !== (scope.environmentId ?? null) ||
    value.scope !== expectedScope ||
    typeof value.name !== "string" ||
    !SECRET_NAME_PATTERN.test(value.name) ||
    !isPositiveInteger(value.latestVersion) ||
    !isDate(value.createdAt) ||
    !isDate(value.updatedAt) ||
    (value.disabledAt !== null && !isDate(value.disabledAt))
  ) {
    throw new SecretRPCError();
  }

  // Construct an allowlisted metadata-only object. Never cache raw RPC replies.
  return {
    id: value.id,
    workspaceId: scope.workspaceId,
    projectId: scope.projectId ?? null,
    environmentId: scope.environmentId ?? null,
    scope: expectedScope,
    name: value.name,
    latestVersion: value.latestVersion,
    createdAt: value.createdAt,
    updatedAt: value.updatedAt,
    disabledAt: value.disabledAt,
  };
}

function parseVersion(value: unknown): SecretVersion {
  if (
    !isRecord(value) ||
    Object.keys(value).length !== 3 ||
    typeof value.id !== "string" ||
    !isPositiveInteger(value.version) ||
    !isDate(value.createdAt)
  ) {
    throw new SecretRPCError();
  }

  return { id: value.id, version: value.version, createdAt: value.createdAt };
}

export async function listSecrets(
  client: Centrifuge,
  scope: SecretScope,
): Promise<SecretMetadata[]> {
  const data = await secretRPC(client, "secret.list", { ...scope });

  if (!isRecord(data) || Object.keys(data).length !== 1 || !Array.isArray(data.secrets)) {
    throw new SecretRPCError();
  }

  const records: unknown[] = data.secrets;
  return records.map((record) => parseSecret(record, scope));
}

export async function listSecretVersions(
  client: Centrifuge,
  scope: SecretScope,
  secretId: string,
): Promise<SecretVersion[]> {
  const data = await secretRPC(client, "secret.versions", { ...scope, secretId });

  if (!isRecord(data) || Object.keys(data).length !== 1 || !Array.isArray(data.versions)) {
    throw new SecretRPCError();
  }

  const versions: unknown[] = data.versions;
  return versions.map(parseVersion).toSorted((a, b) => b.version - a.version);
}

// Base64 is transport encoding, not encryption. Values are never returned by RPC.
export function encodeSecretValue(value: string): string {
  const bytes = new TextEncoder().encode(value);

  try {
    if (bytes.length > MAX_SECRET_BYTES) {
      throw new SecretRPCError(107);
    }

    let binary = "";
    for (const byte of bytes) {
      binary += String.fromCharCode(byte);
    }

    return btoa(binary);
  } finally {
    bytes.fill(0);
  }
}

// This must be called directly from the form, not through a cached mutation.
export async function writeSecret(
  client: Centrifuge,
  scope: SecretScope,
  action: SecretAction,
  name: string,
  valueBase64: string,
): Promise<void> {
  switch (action.kind) {
    case "create": {
      const data = await secretRPC(client, "secret.create", { ...scope, name, valueBase64 });
      parseSecret(data, scope);
      return;
    }
    case "replace": {
      const data = await secretRPC(client, "secret.updateValue", {
        ...scope,
        secretId: action.secret.id,
        valueBase64,
      });
      parseSecret(data, scope, action.secret.id);
      return;
    }
    case "enable":
    case "disable": {
      const data = await secretRPC(
        client,
        action.kind === "enable" ? "secret.enable" : "secret.disable",
        {
          ...scope,
          secretId: action.secret.id,
        },
      );
      parseSecret(data, scope, action.secret.id);
      return;
    }
    case "delete": {
      const data = await secretRPC(client, "secret.delete", {
        ...scope,
        secretId: action.secret.id,
        confirmationName: name,
      });
      if (
        !isRecord(data) ||
        Object.keys(data).length !== 2 ||
        data.workspaceId !== scope.workspaceId ||
        data.secretId !== action.secret.id
      ) {
        throw new SecretRPCError();
      }
      return;
    }
    case "versions":
      throw new SecretRPCError();
  }
}
