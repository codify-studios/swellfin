export type WorkspaceEventType = "project.created";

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
    value.type === "project.created"
  );
}
