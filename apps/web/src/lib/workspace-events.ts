export type WorkspaceEventType =
  | "project.created"
  | "project.updated"
  | "project.archived"
  | "project.restored"
  | "project.deleted";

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
      value.type === "project.deleted")
  );
}
