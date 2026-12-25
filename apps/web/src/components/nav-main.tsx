import { useMenu } from "@refinedev/core";
import { Link, useMatch } from "react-router";

import {
  SidebarGroup,
  SidebarGroupLabel,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
} from "@/components/ui/sidebar";
import { useSidebar } from "@/components/ui/sidebar-context";
import { projectsPath } from "@/lib/projects";
import { canManageSecrets, secretsPath } from "@/lib/secrets";
import { useWorkspace } from "@/providers/workspace-context";

export function NavMain() {
  const { menuItems, selectedKey } = useMenu();
  const { isMobile, setOpenMobile } = useSidebar();
  const { activeWorkspace } = useWorkspace();

  const projectsRoute = useMatch("/projects/*");

  return (
    <SidebarGroup>
      <SidebarGroupLabel>Platform</SidebarGroupLabel>

      <SidebarMenu>
        {menuItems.map(({ key, name, label, icon, route }) => {
          if (!route || (name === "secrets" && !canManageSecrets(activeWorkspace?.role))) {
            return null;
          }

          const destination =
            name === "projects"
              ? projectsPath(activeWorkspace?.id)
              : name === "secrets"
                ? secretsPath(activeWorkspace?.id)
                : route;

          const active = projectsRoute ? name === "projects" : key === selectedKey;

          return (
            <SidebarMenuItem key={key}>
              <SidebarMenuButton
                tooltip={label ?? name}
                isActive={active}
                render={<Link to={destination} />}
                className="rounded-md"
                onClick={() => {
                  if (isMobile) {
                    setOpenMobile(false);
                  }
                }}
              >
                {icon}
                <span>{label ?? name}</span>
              </SidebarMenuButton>
            </SidebarMenuItem>
          );
        })}
      </SidebarMenu>
    </SidebarGroup>
  );
}
