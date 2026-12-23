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
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { getEnvironmentErrorCode, type Environment } from "@/lib/environments";

export type EnvironmentFormValues = {
  name: string;
  slug: string;
  description: string;
};

type EnvironmentFormDialogProps = {
  projectName: string;
  environment?: Environment;
  currentEnvironment?: Environment;
  disabled: boolean;
  pending: boolean;
  error: unknown;
  onSubmit: (values: EnvironmentFormValues) => void;
  onClose: () => void;
};

const encoder = new TextEncoder();

const slugPattern = /^[a-z0-9]+(-[a-z0-9]+)*$/;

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
  switch (getEnvironmentErrorCode(error)) {
    case 101:
      return "Your session is no longer valid.";

    case 103:
      return "You do not have permission to manage this environment.";

    case 107:
      return "Please check your environment details.";

    case 404:
      return "The project or environment could not be found.";

    case 409:
      return "The slug is already in use or the project or environment is archived. Refresh before retrying.";

    default:
      return "Could not confirm the environment change. Refresh before retrying.";
  }
}

export function EnvironmentFormDialog({
  projectName,
  environment,
  currentEnvironment,
  disabled,
  pending,
  error,
  onSubmit,
  onClose,
}: EnvironmentFormDialogProps) {
  const nameId = useId();
  const slugId = useId();
  const descriptionId = useId();

  const editing = environment !== undefined;

  const [name, setName] = useState(environment?.name ?? "");
  const [slugOverride, setSlugOverride] = useState<string | null>(environment?.slug ?? null);
  const [description, setDescription] = useState(environment?.description ?? "");

  const slug = slugOverride ?? generateSlug(name);

  const normalizedName = name.trim();
  const normalizedSlug = slug.trim().toLowerCase();
  const normalizedDescription = description.trim();

  const validLengths =
    encoder.encode(normalizedName).length <= 120 &&
    encoder.encode(normalizedSlug).length <= 63 &&
    encoder.encode(normalizedDescription).length <= 1000;

  const validSlug = slugPattern.test(normalizedSlug);

  const changed =
    !environment ||
    normalizedName !== environment.name ||
    normalizedSlug !== environment.slug ||
    normalizedDescription !== environment.description;

  const stale =
    environment !== undefined &&
    (!currentEnvironment ||
      currentEnvironment.updatedAt !== environment.updatedAt ||
      currentEnvironment.archivedAt !== null ||
      currentEnvironment.slug !== environment.slug ||
      currentEnvironment.name !== environment.name ||
      currentEnvironment.description !== environment.description);

  const canSubmit =
    !disabled &&
    !pending &&
    !stale &&
    changed &&
    validLengths &&
    validSlug &&
    Boolean(normalizedName);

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

    onSubmit({
      name: normalizedName,
      slug: normalizedSlug,
      description: normalizedDescription,
    });
  };

  return (
    <Dialog open onOpenChange={handleOpenChange}>
      <DialogContent className="rounded-lg sm:max-w-lg" showCloseButton={!pending}>
        <DialogHeader>
          <DialogTitle>{editing ? "Edit environment" : "Create environment"}</DialogTitle>

          <DialogDescription>
            {editing
              ? "Update the environment name, slug and description."
              : `Create an environment in ${projectName}.`}
          </DialogDescription>
        </DialogHeader>

        <form onSubmit={handleSubmit} className="space-y-5">
          <div className="space-y-2">
            <Label htmlFor={nameId}>Name</Label>

            <Input
              id={nameId}
              name="name"
              placeholder="Production"
              value={name}
              required
              maxLength={120}
              disabled={pending || stale}
              onChange={(event) => {
                setName(event.target.value);
              }}
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor={slugId}>Slug</Label>

            <Input
              id={slugId}
              name="slug"
              value={slug}
              placeholder="production"
              required
              maxLength={63}
              pattern="[a-z0-9]+(-[a-z0-9]+)*"
              disabled={pending || stale}
              aria-describedby={`${slugId}-description`}
              onChange={(event) => {
                setSlugOverride(event.target.value.toLowerCase());
              }}
            />

            <p id={`${slugId}-description`} className="text-xs text-muted-foreground">
              A unique identifier within the project.
            </p>
          </div>

          <div className="space-y-2">
            <Label htmlFor={descriptionId}>Description</Label>

            <Textarea
              id={descriptionId}
              name="description"
              placeholder="Describe this environment..."
              value={description}
              maxLength={1000}
              rows={4}
              disabled={pending || stale}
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

          {stale && !pending && (
            <p
              role="alert"
              className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
            >
              This environment changed while you were editing. Reopen the dialog to load the latest
              metadata.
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

            <Button type="submit" disabled={!canSubmit} className="rounded-md">
              {pending && <LoaderCircleIcon className="size-4 animate-spin" />}

              {pending
                ? editing
                  ? "Saving..."
                  : "Creating..."
                : editing
                  ? "Save changes"
                  : "Create environment"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
