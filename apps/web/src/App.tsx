import { Authenticated, Refine } from "@refinedev/core";
import routerProvider from "@refinedev/react-router";
import { LayoutDashboardIcon, FolderIcon, ServerIcon, KeyRoundIcon } from "lucide-react";
import { BrowserRouter, Navigate, Route, Routes } from "react-router";

import { AppLayout } from "@/components/app-layout";
import { notificationProvider } from "@/components/refine-ui/notification/notification-provider";
import { Toaster } from "@/components/refine-ui/notification/toaster";
import { ThemeProvider } from "@/components/refine-ui/theme/theme-provider";
import DashboardPage from "@/pages/dashboard";
import LoginPage from "@/pages/login";
import ProjectsPage from "@/pages/projects";
import ProjectDetailsPage from "@/pages/projects/details";
import SecretsPage from "@/pages/secrets";
import TargetsPage from "@/pages/targets";
import { authProvider } from "@/providers/auth-provider";
import { RealtimeProvider } from "@/providers/realtime-provider";
import { WorkspaceProvider } from "@/providers/workspace-provider";

const resources = [
  {
    name: "overview",
    list: "/",
    meta: {
      label: "Overview",
      icon: <LayoutDashboardIcon />,
    },
  },
  {
    name: "projects",
    list: "/projects",
    show: "/projects/:workspaceId/:id",
    meta: {
      label: "Projects",
      icon: <FolderIcon />,
    },
  },
  {
    name: "targets",
    list: "/targets",
    meta: {
      label: "Deployment Targets",
      icon: <ServerIcon />,
    },
  },
  {
    name: "secrets",
    list: "/secrets",
    meta: {
      label: "Secrets",
      icon: <KeyRoundIcon />,
    },
  },
];

export default function App() {
  return (
    <ThemeProvider defaultTheme="dark" storageKey="swellfin-theme">
      <BrowserRouter>
        <Refine
          routerProvider={routerProvider}
          authProvider={authProvider}
          notificationProvider={notificationProvider}
          resources={resources}
          options={{
            disableTelemetry: true,
          }}
        >
          <Routes>
            <Route
              path="/login"
              element={
                <Authenticated key="login" fallback={<LoginPage />}>
                  <Navigate to="/" replace />
                </Authenticated>
              }
            />

            <Route
              element={
                <Authenticated
                  key="protected"
                  redirectOnFail="/login"
                  loading={
                    <div className="flex min-h-svh items-center justify-center">Loading...</div>
                  }
                >
                  <RealtimeProvider>
                    <WorkspaceProvider>
                      <AppLayout />
                    </WorkspaceProvider>
                  </RealtimeProvider>
                </Authenticated>
              }
            >
              <Route index element={<DashboardPage />} />
              <Route path="projects" element={<ProjectsPage />} />
              <Route path="targets" element={<TargetsPage />} />
              <Route path="secrets" element={<SecretsPage />} />
              <Route path="projects/:workspaceId/:id" element={<ProjectDetailsPage />} />
            </Route>

            <Route path="*" element={<Navigate to="/" replace />} />
          </Routes>

          <Toaster />
        </Refine>
      </BrowserRouter>
    </ThemeProvider>
  );
}
