import { useMutation, useQueryClient } from "@tanstack/react-query";
import { State } from "centrifuge";
import { LoaderCircleIcon, PencilIcon } from "lucide-react";
import { useState, type FormEvent } from "react";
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
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import {
  getProjectErrorCode,
  projectQueryKey,
  updateProject,
  type Project,
  type UpdateProjectInput,
} from "@/lib/projects";
import { useRealtime } from "@/providers/realtime-context";

type EditProjectDialogProps = {
  userId: string;
  project: Project;
  refreshing: boolean;
};

const encoder = new TextEncoder();

function getErrorMessage(error: unknown): string {
  switch (getProjectErrorCode(error)) {
    case 101:
      return "Your session is no longer valid.";

    case 103:
      return "You do not have permission to edit this project.";

    case 107:
      return "Please check your project details.";

    case 404:
      return "This project could not be found.";

    case 409:
      return "The slug is already in use or the project was modified. Refresh before retrying.";

    default:
      return "Could not confirm project update. Refresh the project before retrying.";
  }
}

export function EditProjectDialog({ userId, project, refreshing }: EditProjectDialogProps) {
  const { client, connection } = useRealtime();
  const queryClient = useQueryClient();

  const [open, setOpen] = useState(false);
  const [name, setName] = useState(project.name);
  const [slug, setSlug] = useState(project.slug);
  const [description, setDescription] = useState(project.description);
  const [baseUpdatedAt, setBaseUpdatedAt] = useState(project.updatedAt);

  const connected = connection === State.Connected;

  const normalizedName = name.trim();
  const normalizedSlug = slug.trim().toLowerCase();
  const normalizedDescription = description.trim();

  const changed =
    normalizedName !== project.name ||
    normalizedSlug !== project.slug ||
    normalizedDescription !== project.description;

  const stale = open && baseUpdatedAt !== project.updatedAt;

  const validLengths =
    encoder.encode(normalizedName).length <= 120 &&
    encoder.encode(normalizedSlug).length <= 63 &&
    encoder.encode(normalizedDescription).length <= 1000;

  const mutation = useMutation({
    mutationFn: (input: UpdateProjectInput) => {
      if (client.state !== State.Connected) {
        throw new Error("Realtime connection unavailable.");
      }

      return updateProject(client, input);
    },

    retry: false,

    networkMode: "always",

    onSuccess: async (_project, input) => {
      await queryClient.invalidateQueries({
        queryKey: projectQueryKey(userId, input.workspaceId),
      });

      setOpen(false);

      toast.success("Project updated.");
    },
  });

  const handleOpenChange = (nextOpen: boolean) => {
    if (mutation.isPending) {
      return;
    }

    mutation.reset();

    if (nextOpen) {
      setName(project.name);
      setSlug(project.slug);
      setDescription(project.description);
      setBaseUpdatedAt(project.updatedAt);
    }

    setOpen(nextOpen);
  };

  const canSubmit =
    connected &&
    !refreshing &&
    !mutation.isPending &&
    !stale &&
    changed &&
    validLengths &&
    Boolean(normalizedName) &&
    Boolean(normalizedSlug);

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();

    if (!canSubmit) {
      return;
    }

    mutation.mutate({
      workspaceId: project.workspaceId,
      projectId: project.id,
      name: normalizedName,
      slug: normalizedSlug,
      description: normalizedDescription,
    });
  };

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger
        render={
          <Button
            variant="outline"
            size="sm"
            disabled={!connected || refreshing}
            className="rounded-md"
          />
        }
      >
        <PencilIcon className="size-4" />
        Edit project
      </DialogTrigger>

      <DialogContent className="rounded-lg sm:max-w-lg" showCloseButton={!mutation.isPending}>
        <DialogHeader>
          <DialogTitle>Edit project</DialogTitle>

          <DialogDescription>
            Update the name, slug and description of this project.
          </DialogDescription>
        </DialogHeader>

        <form onSubmit={handleSubmit} className="space-y-5">
          <div className="space-y-2">
            <Label htmlFor="edit-project-name">Name</Label>

            <Input
              id="edit-project-name"
              name="name"
              value={name}
              required
              maxLength={120}
              disabled={mutation.isPending}
              onChange={(event) => {
                setName(event.target.value);
              }}
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="edit-project-slug">Slug</Label>

            <Input
              id="edit-project-slug"
              name="slug"
              value={slug}
              required
              maxLength={63}
              pattern="[a-z0-9]+(-[a-z0-9]+)*"
              disabled={mutation.isPending}
              aria-describedby="edit-project-slug-description"
              onChange={(event) => {
                setSlug(event.target.value.toLowerCase());
              }}
            />

            <p id="edit-project-slug-description" className="text-xs text-muted-foreground">
              A unique identifier within the workspace.
            </p>
          </div>

          <div className="space-y-2">
            <Label htmlFor="edit-project-description">Description</Label>

            <Textarea
              id="edit-project-description"
              name="description"
              placeholder="Describe this project..."
              value={description}
              maxLength={1000}
              rows={4}
              disabled={mutation.isPending}
              onChange={(event) => {
                setDescription(event.target.value);
              }}
            />
          </div>

          {!validLengths && (
            <p
              role="alert"
              className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
            >
              One or more fields exceed the permitted UTF-8 byte limit.
            </p>
          )}

          {stale && !mutation.isPending && (
            <p
              role="alert"
              className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
            >
              This project changed while you were editing. Reopen the dialog to load the latest
              metadata.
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

            <Button type="submit" disabled={!canSubmit} className="rounded-md">
              {mutation.isPending && <LoaderCircleIcon className="size-4 animate-spin" />}

              {mutation.isPending ? "Saving..." : "Save changes"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
