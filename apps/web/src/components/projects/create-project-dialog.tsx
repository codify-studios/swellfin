import { useMutation, useQueryClient } from "@tanstack/react-query";
import { State } from "centrifuge";
import { LoaderCircleIcon, PlusIcon } from "lucide-react";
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
import { createProject, projectQueryKey, type CreateProjectInput } from "@/lib/projects";
import { useRealtime } from "@/providers/realtime-context";

type CreateProjectDialogProps = {
  userId: string;
  workspaceId: string;
  workspaceName: string;
};

function generateSlug(name: string): string {
  return name
    .normalize("NFKD")
    .replace(/\p{M}/gu, "")
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 63)
    .replace(/-+$/g, "");
}

function getErrorMessage(error: unknown): string {
  if (typeof error === "object" && error !== null && "code" in error) {
    switch (error.code) {
      case 101:
        return "Your session is no longer valid.";

      case 103:
        return "You do not have permission to create projects.";

      case 107:
        return "Please check your project details.";

      case 409:
        return "A project with this slug already exists.";
    }
  }

  return "Could not confirm project creation. Refresh the project list before retrying.";
}

export function CreateProjectDialog({
  userId,
  workspaceId,
  workspaceName,
}: CreateProjectDialogProps) {
  const { client, connection } = useRealtime();
  const queryClient = useQueryClient();

  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [slugOverride, setSlugOverride] = useState<string | null>(null);
  const [description, setDescription] = useState("");

  const slug = slugOverride ?? generateSlug(name);

  const connected = connection === State.Connected;

  const mutation = useMutation({
    mutationFn: (input: CreateProjectInput) => {
      if (client.state !== State.Connected) {
        throw new Error("Realtime connection unavailable.");
      }

      return createProject(client, input);
    },

    retry: false,

    networkMode: "always",

    onSuccess: async (_project, input) => {
      await queryClient.invalidateQueries({
        queryKey: projectQueryKey(userId, input.workspaceId),
        exact: true,
      });

      setOpen(false);
      setName("");
      setSlugOverride(null);
      setDescription("");

      toast.success("Project created.");
    },
  });

  const handleOpenChange = (nextOpen: boolean) => {
    if (mutation.isPending) {
      return;
    }

    mutation.reset();

    if (!nextOpen) {
      setName("");
      setSlugOverride(null);
      setDescription("");
    }

    setOpen(nextOpen);
  };

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();

    if (!connected || mutation.isPending) {
      return;
    }

    mutation.mutate({
      workspaceId,
      name: name.trim(),
      slug: slug.trim(),
      description: description.trim(),
    });
  };

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger render={<Button disabled={!connected} className="rounded-md" />}>
        <PlusIcon className="size-4" />
        New project
      </DialogTrigger>

      <DialogContent className="rounded-lg sm:max-w-lg" showCloseButton={!mutation.isPending}>
        <DialogHeader>
          <DialogTitle>Create project</DialogTitle>

          <DialogDescription>Create a new project in {workspaceName}.</DialogDescription>
        </DialogHeader>

        <form onSubmit={handleSubmit} className="space-y-5">
          <div className="space-y-2">
            <Label htmlFor="project-name">Name</Label>

            <Input
              id="project-name"
              name="name"
              placeholder="Production Infrastructure"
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
            <Label htmlFor="project-slug">Slug</Label>

            <Input
              id="project-slug"
              name="slug"
              value={slug}
              placeholder="production-infrastructure"
              required
              maxLength={63}
              pattern="[a-z0-9]+(-[a-z0-9]+)*"
              disabled={mutation.isPending}
              aria-describedby="project-slug-description"
              onChange={(event) => {
                setSlugOverride(event.target.value);
              }}
            />

            <p id="project-slug-description" className="text-xs text-muted-foreground">
              A unique identifier within the workspace.
            </p>
          </div>

          <div className="space-y-2">
            <Label htmlFor="project-description">Description</Label>

            <Textarea
              id="project-description"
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

            <Button
              type="submit"
              disabled={!connected || mutation.isPending || !name.trim() || !slug.trim()}
              className="rounded-md"
            >
              {mutation.isPending && <LoaderCircleIcon className="size-4 animate-spin" />}

              {mutation.isPending ? "Creating..." : "Create project"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
