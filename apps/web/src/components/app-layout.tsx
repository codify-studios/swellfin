import { useMenu } from "@refinedev/core";
import { State } from "centrifuge";
import { Outlet } from "react-router";

import { AppSidebar } from "@/components/app-sidebar";
import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbList,
  BreadcrumbPage,
} from "@/components/ui/breadcrumb";
import { Separator } from "@/components/ui/separator";
import { SidebarInset, SidebarProvider, SidebarTrigger } from "@/components/ui/sidebar";
import { cn } from "@/lib/utils";
import { useRealtime } from "@/providers/realtime-context";

export function AppLayout() {
  const { connection } = useRealtime();
  const { menuItems, selectedKey } = useMenu();

  const currentPage = menuItems.find((item) => item.key === selectedKey);

  return (
    <SidebarProvider defaultOpen>
      <AppSidebar />

      <SidebarInset>
        <header className="flex h-14 shrink-0 items-center gap-3 border-b px-4">
          <SidebarTrigger className="rounded-md" />

          <Separator orientation="vertical" className="h-4!" />

          <Breadcrumb>
            <BreadcrumbList>
              <BreadcrumbItem>
                <BreadcrumbPage>
                  {currentPage?.label ?? currentPage?.name ?? "Overview"}
                </BreadcrumbPage>
              </BreadcrumbItem>
            </BreadcrumbList>
          </Breadcrumb>

          <div className="ml-auto flex items-center gap-4">
            <div className="flex items-center gap-2">
              <span
                className={cn(
                  "size-2 rounded-full",
                  connection === State.Connected && "bg-emerald-500",
                  connection === State.Connecting && "bg-amber-500",
                  connection === State.Disconnected && "bg-red-500",
                )}
              />

              <span className="hidden text-xs text-muted-foreground sm:inline">{connection}</span>
            </div>
          </div>
        </header>

        <main className="flex flex-1 flex-col gap-6 p-6">
          <Outlet />
        </main>
      </SidebarInset>
    </SidebarProvider>
  );
}
