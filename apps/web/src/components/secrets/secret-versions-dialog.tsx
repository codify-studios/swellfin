import { useQuery } from "@tanstack/react-query";
import { State } from "centrifuge";
import { useEffect } from "react";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  isSecretAccessError,
  listSecretVersions,
  secretErrorMessage,
  secretVersionsQueryKey,
  type SecretMetadata,
  type SecretScope,
} from "@/lib/secrets";
import { useRealtime } from "@/providers/realtime-context";
import { useSecretAccess } from "@/providers/secret-access-context";

const dateFormatter = new Intl.DateTimeFormat(undefined, {
  dateStyle: "medium",
  timeStyle: "short",
});

export function SecretVersionsDialog({
  userId,
  scope,
  secret,
  onClose,
}: {
  userId: string;
  scope: SecretScope;
  secret: SecretMetadata;
  onClose: () => void;
}) {
  const { client, connection } = useRealtime();
  const { allowed, revoke } = useSecretAccess();

  const query = useQuery({
    queryKey: secretVersionsQueryKey(userId, scope, secret.id),
    queryFn: () => listSecretVersions(client, scope, secret.id),
    enabled: allowed && connection === State.Connected,
    staleTime: 0,
    gcTime: 0,
    retry: false,
  });

  useEffect(() => {
    if (isSecretAccessError(query.error)) {
      revoke();
    }
  }, [query.error, revoke]);

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) {
          onClose();
        }
      }}
    >
      <DialogContent className="max-h-[90vh] overflow-y-auto rounded-lg sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Version history</DialogTitle>
          <DialogDescription>
            <span className="font-mono break-all">{secret.name}</span> — metadata only. Values
            cannot be retrieved.
          </DialogDescription>
        </DialogHeader>

        {query.isError ? (
          <p role="alert" className="text-destructive">
            {secretErrorMessage(query.error)}
          </p>
        ) : query.isPending ? (
          <output className="text-muted-foreground">Loading versions...</output>
        ) : (
          <div className="divide-y rounded-md border">
            {query.data.map((version, index) => (
              <div
                key={version.id}
                className="flex flex-wrap items-center justify-between gap-2 p-3"
              >
                <div>
                  <p className="font-medium">Version {version.version}</p>
                  <time className="text-xs text-muted-foreground" dateTime={version.createdAt}>
                    {dateFormatter.format(new Date(version.createdAt))}
                  </time>
                </div>
                {index === 0 && (
                  <span className="rounded-md bg-muted px-2 py-1 text-xs">Latest</span>
                )}
              </div>
            ))}
          </div>
        )}

        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose} className="rounded-md">
            Close
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
