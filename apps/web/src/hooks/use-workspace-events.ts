import { useQueryClient } from "@tanstack/react-query";
import type { Centrifuge } from "centrifuge";
import { useEffect } from "react";
import { toast } from "sonner";

import { projectQueryKey } from "@/lib/projects";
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

      invalidateProjects();
    });

    subscription.on("publication", ({ data }) => {
      if (!active || !isWorkspaceEvent(data)) {
        return;
      }

      switch (data.type) {
        case "project.created":
        case "project.updated":
        case "project.archived":
        case "project.restored":
        case "project.deleted":
          invalidateProjects();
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

        invalidateProjects();
      }
    });

    subscription.subscribe();

    return () => {
      active = false;

      client.removeSubscription(subscription);
    };
  }, [client, enabled, queryClient, userId, workspaceId]);
}
