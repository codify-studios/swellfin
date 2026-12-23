import {
  ArchiveIcon,
  LoaderCircleIcon,
  RotateCcwIcon,
  Trash2Icon,
  TriangleAlertIcon,
} from "lucide-react";
import { useId, useState, type FormEvent } from "react";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { getEnvironmentErrorCode, type Environment } from "@/lib/environments";

export type EnvironmentLifecycleAction = "archive" | "restore" | "delete";

type EnvironmentLifecycleDialogProps = {
  action: EnvironmentLifecycleAction;
  environment: Environment;
  currentEnvironment: Environment | undefined;
  disabled: boolean;
  pending: boolean;
  error: unknown;
  onConfirm: (confirmationSlug: string) => void;
  onClose: () => void;
};

const actions = {
  archive: {
    title: "Archive environment",
    description: "Remove this environment from the active environment list.",
    message:
      "Archived environments are read-only. Their metadata and reserved slug are retained. The environment can be restored later.",
    confirm: "Archive environment",
    pending: "Archiving...",
    icon: ArchiveIcon,
  },

  restore: {
    title: "Restore environment",
    description: "Return this environment to the active environment list.",
    message:
      "The environment will become active again and authorized workspace members will be able to edit its metadata.",
    confirm: "Restore environment",
    pending: "Restoring...",
    icon: RotateCcwIcon,
  },

  delete: {
    title: "Delete environment permanently",
    description: "This action cannot be undone. The environment cannot be restored after deletion.",
    message:
      "The environment and its metadata will be permanently deleted. Its reserved slug will become available again. Existing audit events will be retained.",
    confirm: "Delete environment",
    pending: "Deleting...",
    icon: Trash2Icon,
  },
};

function getErrorMessage(error: unknown): string {
  switch (getEnvironmentErrorCode(error)) {
    case 101:
      return "Your session is no longer valid.";

    case 103:
      return "You do not have permission to perform this operation.";

    case 107:
      return "The environment request or slug confirmation is invalid.";

    case 404:
      return "The project or environment could not be found.";

    case 409:
      return "The project or environment is not in the required state. Refresh before retrying.";

    default:
      return "Could not confirm the environment operation. Refresh before retrying.";
  }
}

export function EnvironmentLifecycleDialog({
  action,
  environment,
  currentEnvironment,
  disabled,
  pending,
  error,
  onConfirm,
  onClose,
}: EnvironmentLifecycleDialogProps) {
  const confirmationId = useId();

  const [confirmationSlug, setConfirmationSlug] = useState("");

  const config = actions[action];
  const ActionIcon = config.icon;

  const deleting = action === "delete";
  const archived = environment.archivedAt !== null;

  const validLifecycleState = action === "archive" ? !archived : archived;

  const stale =
    !currentEnvironment ||
    currentEnvironment.updatedAt !== environment.updatedAt ||
    currentEnvironment.archivedAt !== environment.archivedAt ||
    currentEnvironment.slug !== environment.slug ||
    currentEnvironment.name !== environment.name ||
    currentEnvironment.description !== environment.description;

  const confirmationMatches = !deleting || confirmationSlug === environment.slug;

  const canSubmit = !disabled && !pending && !stale && validLifecycleState && confirmationMatches;

  const handleOpenChange = (nextOpen: boolean) => {
    if (!nextOpen && !pending) {
      onClose();
    }
  };

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();

    if (!canSubmit) {
      return;
    }

    onConfirm(confirmationSlug);
  };

  return (
    <Dialog open onOpenChange={handleOpenChange}>
      <DialogContent className="rounded-lg sm:max-w-lg" showCloseButton={!pending}>
        <DialogHeader>
          {deleting && (
            <div className="mb-2 flex size-11 items-center justify-center rounded-md border border-destructive/30 bg-destructive/10 text-destructive">
              <TriangleAlertIcon className="size-6" />
            </div>
          )}

          <DialogTitle>{config.title}</DialogTitle>

          <DialogDescription>{config.description}</DialogDescription>
        </DialogHeader>

        <form onSubmit={handleSubmit} className="space-y-5">
          <div className="rounded-md border bg-muted/40 p-4">
            <div className="flex items-start gap-3">
              <div className="flex size-10 shrink-0 items-center justify-center rounded-md border bg-background">
                <ActionIcon className="size-5 text-muted-foreground" />
              </div>

              <div className="min-w-0 flex-1 space-y-1">
                <p className="text-sm font-medium wrap-break-word">{environment.name}</p>

                <p className="font-mono text-xs break-all text-muted-foreground">
                  {environment.slug}
                </p>
              </div>

              <span className="shrink-0 rounded-md border bg-muted px-2 py-1 text-xs text-muted-foreground">
                {archived ? "Archived" : "Active"}
              </span>
            </div>
          </div>

          <p className="text-sm leading-relaxed text-muted-foreground">{config.message}</p>

          {deleting && (
            <div className="space-y-2">
              <Label htmlFor={confirmationId}>Type the environment slug to confirm</Label>

              <p id={`${confirmationId}-description`} className="font-mono text-sm break-all">
                {environment.slug}
              </p>

              <Input
                id={confirmationId}
                name="confirmationSlug"
                value={confirmationSlug}
                placeholder="Enter environment slug"
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
                required
                disabled={pending || stale}
                aria-describedby={`${confirmationId}-description`}
                onChange={(event) => {
                  setConfirmationSlug(event.target.value);
                }}
              />

              <p className="text-xs text-muted-foreground">
                The confirmation must match the environment slug exactly.
              </p>
            </div>
          )}

          {stale && !pending && (
            <p
              role="alert"
              className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
            >
              This environment changed while the dialog was open. Reopen the dialog before
              continuing.
            </p>
          )}

          {error !== null && error !== undefined && !pending && (
            <p
              role="alert"
              className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
            >
              {getErrorMessage(error)}
            </p>
          )}

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={pending}
              className="rounded-md"
              onClick={onClose}
            >
              Cancel
            </Button>

            <Button
              type="submit"
              variant={action === "restore" ? "default" : "destructive"}
              disabled={!canSubmit}
              className="rounded-md"
            >
              {pending ? (
                <LoaderCircleIcon className="size-4 animate-spin" />
              ) : (
                <ActionIcon className="size-4" />
              )}

              {pending ? config.pending : config.confirm}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
