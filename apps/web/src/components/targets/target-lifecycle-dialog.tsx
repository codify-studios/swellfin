import { ArchiveIcon, LoaderCircleIcon, RotateCcwIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { getTargetErrorCode, type DeploymentTarget } from "@/lib/targets";

export type TargetLifecycleAction = "archive" | "restore";

type TargetLifecycleDialogProps = {
  action: TargetLifecycleAction;
  target: DeploymentTarget;
  currentTarget: DeploymentTarget | undefined;
  disabled: boolean;
  pending: boolean;
  error: unknown;
  onConfirm: () => void;
  onClose: () => void;
};

function errorMessage(error: unknown, action: TargetLifecycleAction): string {
  switch (getTargetErrorCode(error)) {
    case 101:
      return "Your session is no longer valid.";
    case 103:
      return "You do not have permission to manage this target.";
    case 404:
      return "The deployment target could not be found.";
    case 409:
      return action === "archive"
        ? "This target may still be assigned to an environment. Remove all assignments before archiving."
        : "The target could not be restored. Refresh before retrying.";
    default:
      return "Could not confirm the target change. Refresh before retrying.";
  }
}

export function TargetLifecycleDialog({
  action,
  target,
  currentTarget,
  disabled,
  pending,
  error,
  onConfirm,
  onClose,
}: TargetLifecycleDialogProps) {
  const archiving = action === "archive";
  const stale =
    !currentTarget ||
    currentTarget.updatedAt !== target.updatedAt ||
    currentTarget.archivedAt !== target.archivedAt ||
    (currentTarget.archivedAt === null) !== archiving;

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !pending) {
          onClose();
        }
      }}
    >
      <DialogContent className="rounded-lg sm:max-w-md" showCloseButton={!pending}>
        <DialogHeader>
          <DialogTitle>
            {archiving ? "Archive deployment target" : "Restore deployment target"}
          </DialogTitle>
          <DialogDescription>
            {archiving
              ? "Archived targets cannot be assigned to environments. All existing assignments must be removed first."
              : "Make this target available for environment assignments again."}
          </DialogDescription>
        </DialogHeader>

        <div className="flex items-center gap-3 rounded-md border bg-muted/40 p-3">
          {archiving ? (
            <ArchiveIcon className="size-5 shrink-0 text-muted-foreground" />
          ) : (
            <RotateCcwIcon className="size-5 shrink-0 text-muted-foreground" />
          )}
          <div className="min-w-0">
            <p className="text-sm font-medium wrap-break-word">{target.name}</p>
            <p className="font-mono text-xs break-all text-muted-foreground">{target.slug}</p>
          </div>
        </div>

        {stale && !pending && (
          <p role="alert" className="text-sm text-destructive">
            This target changed. Reopen the dialog to load the latest state.
          </p>
        )}

        {error !== null && error !== undefined && !pending && (
          <p
            role="alert"
            className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
          >
            {errorMessage(error, action)}
          </p>
        )}

        <DialogFooter>
          <Button type="button" variant="outline" disabled={pending} onClick={onClose}>
            Cancel
          </Button>
          <Button type="button" disabled={disabled || pending || stale} onClick={onConfirm}>
            {pending && <LoaderCircleIcon className="size-4 animate-spin" />}
            {pending
              ? archiving
                ? "Archiving..."
                : "Restoring..."
              : archiving
                ? "Archive target"
                : "Restore target"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
