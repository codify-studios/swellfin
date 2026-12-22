import { useMenu } from "@refinedev/core";
import { Link } from "react-router";

import {
  SidebarGroup,
  SidebarGroupLabel,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
} from "@/components/ui/sidebar";
import { useSidebar } from "@/components/ui/sidebar-context";

export function NavMain() {
  const { menuItems, selectedKey } = useMenu();
  const { isMobile, setOpenMobile } = useSidebar();

  return (
    <SidebarGroup>
      <SidebarGroupLabel>Platform</SidebarGroupLabel>

      <SidebarMenu>
        {menuItems.map(({ key, name, label, icon, route }) => {
          if (!route) {
            return null;
          }

          return (
            <SidebarMenuItem key={key}>
              <SidebarMenuButton
                tooltip={label ?? name}
                isActive={key === selectedKey}
                render={<Link to={route} />}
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
