export type WorkspaceEventType =
  | "project.created"
  | "project.updated"
  | "project.archived"
  | "project.restored"
  | "project.deleted"
  | "environment.created"
  | "environment.updated"
  | "environment.archived"
  | "environment.restored"
  | "environment.deleted"
  | "target.created"
  | "target.updated"
  | "target.archived"
  | "target.restored"
  | "environment.target.bound"
  | "environment.target.unbound";

export type WorkspaceEvent = {
  type: WorkspaceEventType;
};

export function workspaceChannel(workspaceId: string): string {
  return `workspace:${workspaceId}`;
}

export function isWorkspaceEvent(value: unknown): value is WorkspaceEvent {
  return (
    typeof value === "object" &&
    value !== null &&
    "type" in value &&
    (value.type === "project.created" ||
      value.type === "project.updated" ||
      value.type === "project.archived" ||
      value.type === "project.restored" ||
      value.type === "project.deleted" ||
      value.type === "environment.created" ||
      value.type === "environment.updated" ||
      value.type === "environment.archived" ||
      value.type === "environment.restored" ||
      value.type === "environment.deleted" ||
      value.type === "target.created" ||
      value.type === "target.updated" ||
      value.type === "target.archived" ||
      value.type === "target.restored" ||
      value.type === "environment.target.bound" ||
      value.type === "environment.target.unbound")
  );
}
