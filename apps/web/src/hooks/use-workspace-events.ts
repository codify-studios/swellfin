import { useQueryClient } from "@tanstack/react-query";
import type { Centrifuge } from "centrifuge";
import { useEffect } from "react";
import { toast } from "sonner";

import { environmentQueryKey } from "@/lib/environments";
import { projectQueryKey } from "@/lib/projects";
import { targetQueryKey } from "@/lib/targets";
import { isWorkspaceEvent, workspaceChannel } from "@/lib/workspace-events";

type UseWorkspaceEventsOptions = {
  client: Centrifuge;
  userId: string | undefined;
  workspaceId: string | undefined;
  enabled: boolean;
};

export function useWorkspaceEvents({
  client,
  userId,
  workspaceId,
  enabled,
}: UseWorkspaceEventsOptions): void {
  const queryClient = useQueryClient();

  useEffect((): (() => void) | undefined => {
    if (!enabled || !userId || !workspaceId) {
      return undefined;
    }

    const channel = workspaceChannel(workspaceId);

    if (client.getSubscription(channel)) {
      toast.error("Workspace subscription already registered.");
      return undefined;
    }

    const subscription = client.newSubscription(channel);

    let active = true;
    let notified = false;

    const invalidateProjects = () => {
      if (!active) {
        return;
      }

      void queryClient.invalidateQueries({
        queryKey: projectQueryKey(userId, workspaceId),
      });
    };

    const invalidateEnvironments = () => {
      if (!active) {
        return;
      }

      void queryClient.invalidateQueries({
        queryKey: environmentQueryKey(userId, workspaceId),
      });
    };

    const invalidateTargets = () => {
      if (!active) {
        return;
      }

      void queryClient.invalidateQueries({
        queryKey: targetQueryKey(userId, workspaceId),
      });
    };

    const invalidateWorkspaceResources = () => {
      invalidateProjects();
      invalidateEnvironments();
      invalidateTargets();
    };

    const notifyUnavailable = () => {
      if (!active || notified) {
        return;
      }

      notified = true;

      toast.warning("Workspace live updates are unavailable.");
    };

    subscription.on("subscribed", () => {
      if (!active) {
        return;
      }

      notified = false;

      invalidateWorkspaceResources();
    });

    subscription.on("publication", ({ data }) => {
      if (!active || !isWorkspaceEvent(data)) {
        return;
      }

      switch (data.type) {
        case "project.created":
        case "project.updated":
          invalidateProjects();
          break;

        case "project.archived":
        case "project.restored":
        case "project.deleted":
          invalidateWorkspaceResources();
          break;

        case "environment.created":
        case "environment.updated":
        case "environment.archived":
        case "environment.restored":
        case "environment.deleted":
        case "environment.target.bound":
        case "environment.target.unbound":
          invalidateEnvironments();
          break;

        case "target.created":
        case "target.updated":
        case "target.archived":
        case "target.restored":
          invalidateTargets();
          break;
      }
    });

    subscription.on("error", () => {
      notifyUnavailable();
    });

    subscription.on("unsubscribed", ({ code }) => {
      if (!active) {
        return;
      }

      notifyUnavailable();

      if (code === 101 || code === 103) {
        void queryClient.invalidateQueries({
          queryKey: ["swellfin", "workspaces", userId],
          exact: true,
        });

        invalidateWorkspaceResources();
      }
    });

    subscription.subscribe();

    return () => {
      active = false;

      client.removeSubscription(subscription);
    };
  }, [client, enabled, queryClient, userId, workspaceId]);
}
