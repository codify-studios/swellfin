import type { ComponentProps } from "react";
import { Link } from "react-router";

import { NavMain } from "@/components/nav-main";
import { NavUser } from "@/components/nav-user";
import { TeamSwitcher } from "@/components/team-switcher";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarRail,
} from "@/components/ui/sidebar";

export function AppSidebar(props: ComponentProps<typeof Sidebar>) {
  return (
    <Sidebar {...props} collapsible="icon" variant="sidebar">
      <SidebarHeader>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton
              size="lg"
              tooltip="swellfin"
              aria-label="swellfin"
              render={<Link to="/" />}
              className="rounded-md"
            >
              <img
                src="/swellfin-favicon.png"
                alt=""
                className="size-8 shrink-0 rounded-md object-contain"
              />

              <span className="truncate text-lg font-bold">swellfin</span>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>

        <TeamSwitcher />
      </SidebarHeader>

      <SidebarContent>
        <NavMain />
      </SidebarContent>

      <SidebarFooter>
        <NavUser />
      </SidebarFooter>

      <SidebarRail />
    </Sidebar>
  );
}
