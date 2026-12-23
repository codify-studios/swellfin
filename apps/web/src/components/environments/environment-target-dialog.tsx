import { LoaderCircleIcon } from "lucide-react";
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
import { Label } from "@/components/ui/label";
import { getEnvironmentErrorCode, type Environment } from "@/lib/environments";
import { targetProviderLabel, type DeploymentTarget } from "@/lib/targets";

type EnvironmentTargetDialogProps = {
  environment: Environment;
  currentEnvironment: Environment | undefined;
  targets: DeploymentTarget[];
  targetsLoading: boolean;
  targetsError: boolean;
  disabled: boolean;
  pending: boolean;
  error: unknown;
  onReloadTargets: () => void;
  onSubmit: (targetId: string | null) => void;
  onClose: () => void;
};

function errorMessage(error: unknown): string {
  switch (getEnvironmentErrorCode(error)) {
    case 101:
      return "Your session is no longer valid.";
    case 103:
      return "You do not have permission to change deployment targets.";
    case 404:
      return "The environment or deployment target is unavailable.";
    case 409:
      return "The project, environment or target is archived. Refresh before retrying.";
    default:
      return "Could not confirm the target assignment. Refresh before retrying.";
  }
}

export function EnvironmentTargetDialog({
  environment,
  currentEnvironment,
  targets,
  targetsLoading,
  targetsError,
  disabled,
  pending,
  error,
  onReloadTargets,
  onSubmit,
  onClose,
}: EnvironmentTargetDialogProps) {
  const targetSelectId = useId();
  const [selection, setSelection] = useState(environment.deploymentTargetId ?? "");

  const targetId = selection === "" ? null : selection;
  const stale =
    !currentEnvironment ||
    currentEnvironment.updatedAt !== environment.updatedAt ||
    currentEnvironment.deploymentTargetId !== environment.deploymentTargetId ||
    currentEnvironment.archivedAt !== null;

  const eligible =
    targetId === null || targets.some((item) => item.id === targetId && item.archivedAt === null);
  const canSubmit =
    !disabled &&
    !pending &&
    !stale &&
    !targetsLoading &&
    !targetsError &&
    eligible &&
    targetId !== environment.deploymentTargetId;

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();

    if (canSubmit) {
      onSubmit(targetId);
    }
  };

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
          <DialogTitle>Deployment target</DialogTitle>
          <DialogDescription>
            Select the deployment destination for {environment.name}. This changes the environment
            configuration only.
          </DialogDescription>
        </DialogHeader>

        <form className="space-y-5" onSubmit={handleSubmit}>
          <div className="space-y-2">
            <Label htmlFor={targetSelectId}>Target</Label>
            <select
              id={targetSelectId}
              name="target"
              value={selection}
              disabled={disabled || pending || stale || targetsLoading || targetsError}
              className="h-9 w-full rounded-md border border-input bg-background px-3 text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50"
              onChange={(event) => {
                setSelection(event.target.value);
              }}
            >
              <option value="">No deployment target</option>
              {selection && !eligible && (
                <option value={selection} disabled>
                  Selected target unavailable
                </option>
              )}
              {targets.map((target) => (
                <option key={target.id} value={target.id}>
                  {target.name} ({targetProviderLabel(target.provider)} · {target.slug})
                </option>
              ))}
            </select>

            {targetsLoading && (
              <output className="text-sm text-muted-foreground">
                Loading deployment targets...
              </output>
            )}

            {targetsError ? (
              <div className="flex items-center justify-between gap-2">
                <p role="alert" className="text-sm text-destructive">
                  Deployment targets could not be loaded.
                </p>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={onReloadTargets}
                  disabled={pending}
                >
                  Retry
                </Button>
              </div>
            ) : !targetsLoading && targets.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                No active deployment targets. Create one in Deployment Targets first.
              </p>
            ) : null}
          </div>

          {stale && !pending && (
            <p role="alert" className="text-sm text-destructive">
              This environment changed. Reopen the dialog to load the latest state.
            </p>
          )}

          {!eligible && !targetsLoading && !targetsError && (
            <p role="alert" className="text-sm text-destructive">
              The selected target is no longer available. Choose an active target or remove the
              assignment.
            </p>
          )}

          {error !== null && error !== undefined && !pending && (
            <p
              role="alert"
              className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
            >
              {errorMessage(error)}
            </p>
          )}

          <DialogFooter>
            <Button type="button" variant="outline" disabled={pending} onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" disabled={!canSubmit}>
              {pending && <LoaderCircleIcon className="size-4 animate-spin" />}
              {pending ? "Saving..." : targetId === null ? "Remove assignment" : "Save assignment"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
