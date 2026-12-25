import { useQueryClient } from "@tanstack/react-query";
import type { Centrifuge } from "centrifuge";
import { useCallback, useEffect, useState } from "react";
import { toast } from "sonner";

import { isSecretChanged, secretChannel, secretQueryKey } from "@/lib/secrets";
import type { SecretAccess } from "@/providers/secret-access-context";

type SecretEventsOptions = {
  client: Centrifuge;
  userId: string | undefined;
  workspaceId: string | undefined;
  enabled: boolean;
};

export function useSecretEvents({
  client,
  userId,
  workspaceId,
  enabled,
}: SecretEventsOptions): SecretAccess {
  const queryClient = useQueryClient();
  const [grant, setGrant] = useState<{ userId: string; workspaceId: string } | null>(null);

  const purge = useCallback(() => {
    const queryKey = secretQueryKey(userId, workspaceId);
    void queryClient.cancelQueries({ queryKey });
    queryClient.removeQueries({ queryKey });
  }, [queryClient, userId, workspaceId]);

  const revoke = useCallback(() => {
    setGrant(null);
    purge();
    void queryClient.invalidateQueries({
      queryKey: ["swellfin", "workspaces", userId],
      exact: true,
    });
  }, [purge, queryClient, userId]);

  useEffect((): (() => void) | undefined => {
    if (!enabled || !userId || !workspaceId) {
      return undefined;
    }

    const channel = secretChannel(workspaceId);
    if (client.getSubscription(channel)) {
      toast.warning("Secret access verification is unavailable.");
      return undefined;
    }

    const subscription = client.newSubscription(channel);
    let active = true;
    let notified = false;

    const notifyUnavailable = () => {
      if (active && !notified) {
        notified = true;
        toast.warning("Secret live updates are unavailable.");
      }
    };

    const invalidate = () => {
      if (active) {
        void queryClient.invalidateQueries({ queryKey: secretQueryKey(userId, workspaceId) });
      }
    };

    subscription.on("subscribed", () => {
      if (!active) {
        return;
      }

      notified = false;
      setGrant({ userId, workspaceId });
      invalidate();
    });

    subscription.on("publication", ({ data }) => {
      if (isSecretChanged(data)) {
        invalidate();
      }
    });

    subscription.on("subscribing", () => {
      if (active) {
        setGrant(null);
        purge();
      }
    });

    subscription.on("unsubscribed", ({ code }) => {
      if (!active) {
        return;
      }

      setGrant(null);
      purge();
      if (code === 101 || code === 103) {
        revoke();
      }
      notifyUnavailable();
    });

    subscription.on("error", () => {
      notifyUnavailable();
    });

    subscription.subscribe();

    return () => {
      active = false;
      setGrant(null);
      client.removeSubscription(subscription);
      purge();
    };
  }, [client, enabled, purge, queryClient, revoke, userId, workspaceId]);

  return {
    workspaceId,
    allowed:
      enabled && grant !== null && grant.userId === userId && grant.workspaceId === workspaceId,
    revoke,
  };
}
