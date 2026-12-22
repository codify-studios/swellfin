import { Building2Icon, CheckIcon, ChevronsUpDownIcon } from "lucide-react";

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { SidebarMenu, SidebarMenuButton, SidebarMenuItem } from "@/components/ui/sidebar";
import { useSidebar } from "@/components/ui/sidebar-context";
import { useWorkspace, type WorkspaceStatus } from "@/providers/workspace-context";

const statusLabels: Record<WorkspaceStatus, string> = {
  loading: "Loading workspaces...",
  ready: "No workspaces",
  offline: "Connecting...",
  error: "Workspaces unavailable",
};

export function TeamSwitcher() {
  const { isMobile } = useSidebar();

  const { workspaces, activeWorkspace, status, selectWorkspace } = useWorkspace();

  const label = activeWorkspace?.name ?? statusLabels[status];

  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <SidebarMenuButton
                size="lg"
                tooltip={label}
                aria-label={`Select workspace: ${label}`}
                disabled={status !== "ready" || !activeWorkspace}
                className="rounded-md border border-sidebar-border"
              />
            }
          >
            <div className="flex size-8 shrink-0 items-center justify-center rounded-md bg-sidebar-accent">
              <Building2Icon className="size-4" />
            </div>

            <div className="grid flex-1 text-left leading-tight">
              <span className="truncate text-sm font-medium">{label}</span>

              {activeWorkspace && (
                <span className="truncate text-xs text-muted-foreground capitalize">
                  {activeWorkspace.role}
                </span>
              )}
            </div>

            <ChevronsUpDownIcon className="ml-auto size-4" />
          </DropdownMenuTrigger>

          <DropdownMenuContent
            align="start"
            side={isMobile ? "bottom" : "right"}
            sideOffset={4}
            className="min-w-56 rounded-md"
          >
            <DropdownMenuGroup>
              <DropdownMenuLabel>Workspaces</DropdownMenuLabel>

              {workspaces.map((workspace) => (
                <DropdownMenuItem
                  key={workspace.id}
                  onClick={() => selectWorkspace(workspace.id)}
                  className="gap-3 rounded-sm"
                >
                  <Building2Icon className="size-4" />

                  <div className="grid flex-1">
                    <span className="truncate font-medium">{workspace.name}</span>

                    <span className="text-xs text-muted-foreground capitalize">
                      {workspace.role}
                    </span>
                  </div>

                  {workspace.id === activeWorkspace?.id && (
                    <CheckIcon className="ml-auto size-4 text-primary" />
                  )}
                </DropdownMenuItem>
              ))}
            </DropdownMenuGroup>
          </DropdownMenuContent>
        </DropdownMenu>
      </SidebarMenuItem>
    </SidebarMenu>
  );
}
