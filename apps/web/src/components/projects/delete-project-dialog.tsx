import { ArchiveIcon, LoaderCircleIcon, Trash2Icon, TriangleAlertIcon } from "lucide-react";
import { useState, type FormEvent } from "react";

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
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { getProjectErrorCode, type Project } from "@/lib/projects";

type DeleteProjectDialogProps = {
  project: Project;
  refreshing: boolean;
  pending: boolean;
  error: unknown;
  onConfirm: (confirmationSlug: string) => void;
  onReset: () => void;
};

function getErrorMessage(error: unknown): string {
  switch (getProjectErrorCode(error)) {
    case 101:
      return "Your session is no longer valid.";

    case 103:
      return "Only workspace owners can permanently delete projects.";

    case 107:
      return "The project slug confirmation is invalid.";

    case 404:
      return "This project could not be found.";

    case 409:
      return "The project must be archived, unchanged and contain no environments before deletion. Restore the project to remove any remaining environments.";

    default:
      return "Could not confirm project deletion. Refresh the project before retrying.";
  }
}

export function DeleteProjectDialog({
  project,
  refreshing,
  pending,
  error,
  onConfirm,
  onReset,
}: DeleteProjectDialogProps) {
  const [open, setOpen] = useState(false);
  const [confirmationSlug, setConfirmationSlug] = useState("");
  const [baseUpdatedAt, setBaseUpdatedAt] = useState(project.updatedAt);
  const [baseArchivedAt, setBaseArchivedAt] = useState(project.archivedAt);

  const archived = project.archivedAt !== null;

  const stale =
    open &&
    (baseUpdatedAt !== project.updatedAt || baseArchivedAt !== project.archivedAt || !archived);

  const confirmationMatches = confirmationSlug === project.slug;

  const canSubmit = open && archived && !refreshing && !pending && !stale && confirmationMatches;

  const handleOpenChange = (nextOpen: boolean) => {
    if (pending) {
      return;
    }

    onReset();

    setConfirmationSlug("");

    if (nextOpen) {
      setBaseUpdatedAt(project.updatedAt);
      setBaseArchivedAt(project.archivedAt);
    }

    setOpen(nextOpen);
  };

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();

    if (!canSubmit) {
      return;
    }

    onConfirm(confirmationSlug);
  };

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger
        render={
          <Button
            variant="outline"
            size="sm"
            disabled={!archived || refreshing || pending}
            className="rounded-md text-destructive hover:text-destructive"
          />
        }
      >
        <Trash2Icon className="size-4" />
        Delete project
      </DialogTrigger>

      <DialogContent className="rounded-lg sm:max-w-lg" showCloseButton={!pending}>
        <DialogHeader>
          <div className="mb-2 flex size-11 items-center justify-center rounded-md border border-destructive/30 bg-destructive/10 text-destructive">
            <TriangleAlertIcon className="size-6" />
          </div>

          <DialogTitle>Delete project permanently</DialogTitle>

          <DialogDescription>
            This action cannot be undone. The project cannot be restored after deletion.
          </DialogDescription>
        </DialogHeader>

        <form onSubmit={handleSubmit} className="space-y-5">
          <div className="rounded-md border bg-muted/40 p-4">
            <div className="flex items-start gap-3">
              <div className="flex size-10 shrink-0 items-center justify-center rounded-md border bg-background">
                <ArchiveIcon className="size-5 text-muted-foreground" />
              </div>

              <div className="min-w-0 flex-1 space-y-1">
                <p className="text-sm font-medium wrap-break-word">{project.name}</p>

                <p className="font-mono text-xs break-all text-muted-foreground">{project.slug}</p>
              </div>

              <span className="shrink-0 rounded-md border bg-muted px-2 py-1 text-xs text-muted-foreground">
                Archived
              </span>
            </div>
          </div>

          <p className="text-sm leading-relaxed text-muted-foreground">
            The project and its metadata will be permanently deleted. Its reserved slug will become
            available again. Existing audit events will be retained. All environments must be
            permanently deleted first.
          </p>

          <div className="space-y-2">
            <Label htmlFor="delete-project-confirmation">Type the project slug to confirm</Label>

            <p id="delete-project-confirmation-description" className="font-mono text-sm break-all">
              {project.slug}
            </p>

            <Input
              id="delete-project-confirmation"
              name="confirmationSlug"
              value={confirmationSlug}
              placeholder="Enter project slug"
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              required
              disabled={pending || stale}
              aria-describedby="delete-project-confirmation-description"
              onChange={(event) => {
                setConfirmationSlug(event.target.value);
              }}
            />

            <p className="text-xs text-muted-foreground">
              The confirmation must match the project slug exactly.
            </p>
          </div>

          {stale && !pending && (
            <p
              role="alert"
              className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
            >
              This project changed while the dialog was open. Reopen the dialog before attempting
              deletion.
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
              onClick={() => handleOpenChange(false)}
            >
              Cancel
            </Button>

            <Button
              type="submit"
              variant="destructive"
              disabled={!canSubmit}
              className="rounded-md"
            >
              {pending ? (
                <LoaderCircleIcon className="size-4 animate-spin" />
              ) : (
                <Trash2Icon className="size-4" />
              )}

              {pending ? "Deleting..." : "Delete project"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
