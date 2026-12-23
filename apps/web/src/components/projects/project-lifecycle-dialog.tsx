import { useMutation, useQueryClient } from "@tanstack/react-query";
import { State } from "centrifuge";
import { ArchiveIcon, LoaderCircleIcon, RotateCcwIcon } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import {
  archiveProject,
  getProjectErrorCode,
  projectQueryKey,
  restoreProject,
  type Project,
  type ProjectLifecycleInput,
} from "@/lib/projects";
import { useRealtime } from "@/providers/realtime-context";

type ProjectLifecycleDialogProps = {
  userId: string;
  project: Project;
  refreshing: boolean;
};

type LifecycleMutationInput = ProjectLifecycleInput & {
  archived: boolean;
};

function getErrorMessage(error: unknown): string {
  switch (getProjectErrorCode(error)) {
    case 101:
      return "Your session is no longer valid.";

    case 103:
      return "You do not have permission to change this project's archival state.";

    case 107:
      return "The project request is invalid.";

    case 404:
      return "This project could not be found.";

    case 409:
      return "The project was modified. Refresh before retrying.";

    default:
      return "Could not confirm the project lifecycle change. Refresh before retrying.";
  }
}

export function ProjectLifecycleDialog({
  userId,
  project,
  refreshing,
}: ProjectLifecycleDialogProps) {
  const { client, connection } = useRealtime();
  const queryClient = useQueryClient();

  const [open, setOpen] = useState(false);
  const [targetArchived, setTargetArchived] = useState(project.archivedAt === null);
  const [baseUpdatedAt, setBaseUpdatedAt] = useState(project.updatedAt);

  const connected = connection === State.Connected;
  const archived = project.archivedAt !== null;

  const stale = open && (baseUpdatedAt !== project.updatedAt || targetArchived === archived);

  const mutation = useMutation({
    mutationFn: (input: LifecycleMutationInput) => {
      if (client.state !== State.Connected) {
        throw new Error("Realtime connection unavailable.");
      }

      const request: ProjectLifecycleInput = {
        workspaceId: input.workspaceId,
        projectId: input.projectId,
      };

      return input.archived ? archiveProject(client, request) : restoreProject(client, request);
    },

    retry: false,

    networkMode: "always",

    onSuccess: async (_project, input) => {
      await queryClient.invalidateQueries({
        queryKey: projectQueryKey(userId, input.workspaceId),
      });

      setOpen(false);

      toast.success(input.archived ? "Project archived." : "Project restored.");
    },

    onError: async (_error, input) => {
      await queryClient.invalidateQueries({
        queryKey: projectQueryKey(userId, input.workspaceId),
      });
    },
  });

  const handleOpenChange = (nextOpen: boolean) => {
    if (mutation.isPending) {
      return;
    }

    mutation.reset();

    if (nextOpen) {
      setTargetArchived(!archived);
      setBaseUpdatedAt(project.updatedAt);
    }

    setOpen(nextOpen);
  };

  const canSubmit = connected && !refreshing && !mutation.isPending && !stale;

  const handleConfirm = () => {
    if (!canSubmit) {
      return;
    }

    mutation.mutate({
      workspaceId: project.workspaceId,
      projectId: project.id,
      archived: targetArchived,
    });
  };

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger
        render={
          <Button
            variant="outline"
            size="sm"
            disabled={!connected || refreshing || mutation.isPending}
            className="rounded-md"
          />
        }
      >
        {archived ? <RotateCcwIcon className="size-4" /> : <ArchiveIcon className="size-4" />}

        {archived ? "Restore project" : "Archive project"}
      </DialogTrigger>

      <DialogContent className="rounded-lg sm:max-w-lg" showCloseButton={!mutation.isPending}>
        <DialogHeader>
          <DialogTitle>{targetArchived ? "Archive project" : "Restore project"}</DialogTitle>

          <DialogDescription>
            {targetArchived
              ? "Archive this project to remove it from the active project list."
              : "Restore this project to the active project list."}
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-4">
          <div className="rounded-md border bg-muted/40 p-4">
            <div className="flex items-start gap-3">
              <div className="flex size-10 shrink-0 items-center justify-center rounded-md border bg-background">
                {targetArchived ? (
                  <ArchiveIcon className="size-5" />
                ) : (
                  <RotateCcwIcon className="size-5" />
                )}
              </div>

              <div className="min-w-0 space-y-1">
                <p className="text-sm font-medium wrap-break-word">{project.name}</p>

                <p className="font-mono text-xs break-all text-muted-foreground">{project.slug}</p>
              </div>
            </div>
          </div>

          <p className="text-sm leading-relaxed text-muted-foreground">
            {targetArchived
              ? "Archived projects are read-only. Project data and its reserved slug are retained. You can restore the project at any time."
              : "The project will become active again and authorized workspace members will be able to edit its metadata."}
          </p>

          {stale && !mutation.isPending && (
            <p
              role="alert"
              className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
            >
              This project changed while the dialog was open. Reopen the dialog to continue.
            </p>
          )}

          {mutation.isError && (
            <p
              role="alert"
              className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
            >
              {getErrorMessage(mutation.error)}
            </p>
          )}
        </div>

        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            disabled={mutation.isPending}
            className="rounded-md"
            onClick={() => handleOpenChange(false)}
          >
            Cancel
          </Button>

          <Button
            type="button"
            variant={targetArchived ? "destructive" : "default"}
            disabled={!canSubmit}
            className="rounded-md"
            onClick={handleConfirm}
          >
            {mutation.isPending && <LoaderCircleIcon className="size-4 animate-spin" />}

            {mutation.isPending
              ? targetArchived
                ? "Archiving..."
                : "Restoring..."
              : targetArchived
                ? "Archive project"
                : "Restore project"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
