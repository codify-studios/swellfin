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
import {
  getTargetErrorCode,
  isTargetProvider,
  targetProviderLabel,
  type DeploymentTarget,
  type TargetProvider,
  type TargetProviderDefinition,
} from "@/lib/targets";

export type TargetFormValues = {
  name: string;
  slug: string;
  description: string;
  provider: TargetProvider;
};

type TargetFormDialogProps = {
  workspaceName: string;
  target?: DeploymentTarget;
  currentTarget?: DeploymentTarget;
  providers: TargetProviderDefinition[];
  providersLoading: boolean;
  providersError: boolean;
  onReloadProviders: () => void;
  disabled: boolean;
  pending: boolean;
  error: unknown;
  onSubmit: (values: TargetFormValues) => void;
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
  switch (getTargetErrorCode(error)) {
    case 101:
      return "Your session is no longer valid.";

    case 103:
      return "You do not have permission to manage this target.";

    case 107:
      return "Please check your target details.";

    case 404:
      return "The deployment target could not be found.";

    case 409:
      return "The slug is already in use or the deployment target is archived. Refresh before retrying.";

    default:
      return "Could not confirm the target change. Refresh before retrying.";
  }
}

export function TargetFormDialog({
  workspaceName,
  target,
  currentTarget,
  providers,
  providersLoading,
  providersError,
  onReloadProviders,
  disabled,
  pending,
  error,
  onSubmit,
  onClose,
}: TargetFormDialogProps) {
  const nameId = useId();
  const slugId = useId();
  const descriptionId = useId();
  const providerId = useId();

  const editing = target !== undefined;

  const [provider, setProvider] = useState<TargetProvider | "">(target?.provider ?? "");
  const [name, setName] = useState(target?.name ?? "");
  const [slugOverride, setSlugOverride] = useState<string | null>(target?.slug ?? null);
  const [description, setDescription] = useState(target?.description ?? "");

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
    !target ||
    normalizedName !== target.name ||
    normalizedSlug !== target.slug ||
    normalizedDescription !== target.description;

  const stale =
    target !== undefined &&
    (!currentTarget ||
      currentTarget.updatedAt !== target.updatedAt ||
      currentTarget.archivedAt !== null ||
      currentTarget.slug !== target.slug ||
      currentTarget.name !== target.name ||
      currentTarget.description !== target.description ||
      currentTarget.provider !== target.provider);

  const validProvider =
    isTargetProvider(provider) &&
    (editing ||
      (!providersLoading && !providersError && providers.some((item) => item.id === provider)));

  const canSubmit =
    validProvider &&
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

    if (!canSubmit || !isTargetProvider(provider)) {
      return;
    }

    onSubmit({
      name: normalizedName,
      slug: normalizedSlug,
      description: normalizedDescription,
      provider,
    });
  };

  return (
    <Dialog open onOpenChange={handleOpenChange}>
      <DialogContent className="rounded-lg sm:max-w-lg" showCloseButton={!pending}>
        <DialogHeader>
          <DialogTitle>
            {editing ? "Edit deployment target" : "Create deployment target"}
          </DialogTitle>

          <DialogDescription>
            {editing
              ? "Update the target name, slug and description."
              : `Create a deployment target in ${workspaceName}.`}
          </DialogDescription>
        </DialogHeader>

        <form onSubmit={handleSubmit} className="space-y-5">
          <div className="space-y-2">
            {target ? (
              <>
                <p className="text-sm font-medium">Provider</p>
                <p className="rounded-md border bg-muted/40 px-3 py-2 text-sm">
                  {targetProviderLabel(target.provider)}
                </p>
                <p className="text-xs text-muted-foreground">
                  The provider cannot be changed after creation.
                </p>
              </>
            ) : (
              <>
                <Label htmlFor={providerId}>Provider</Label>
                <select
                  id={providerId}
                  name="provider"
                  required
                  value={provider}
                  disabled={pending || disabled || providersLoading || providersError}
                  className="h-9 w-full rounded-md border border-input bg-background px-3 text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50"
                  onChange={(event) => {
                    const value = event.target.value;
                    setProvider(isTargetProvider(value) ? value : "");
                  }}
                >
                  <option value="">
                    {providersLoading ? "Loading providers..." : "Select a provider"}
                  </option>
                  {providers.map((item) => (
                    <option key={item.id} value={item.id}>
                      {item.name}
                    </option>
                  ))}
                </select>
                {provider && (
                  <p className="text-xs text-muted-foreground">
                    {providers.find((item) => item.id === provider)?.description}
                  </p>
                )}
                {providersError && (
                  <div className="flex items-center justify-between gap-2">
                    <p role="alert" className="text-sm text-destructive">
                      Provider catalog could not be loaded.
                    </p>
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={pending || providersLoading}
                      onClick={onReloadProviders}
                    >
                      Retry
                    </Button>
                  </div>
                )}
                <p className="text-xs text-muted-foreground">
                  This registers a deployment target. Host connection is not part of this setup.
                </p>
              </>
            )}
          </div>

          <div className="space-y-2">
            <Label htmlFor={nameId}>Name</Label>

            <Input
              id={nameId}
              name="name"
              placeholder="Production host"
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
              placeholder="production-host"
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
              A unique identifier within the workspace.
            </p>
          </div>

          <div className="space-y-2">
            <Label htmlFor={descriptionId}>Description</Label>

            <Textarea
              id={descriptionId}
              name="description"
              placeholder="Describe this target..."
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
              This target changed while you were editing. Reopen the dialog to load the latest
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
                  : "Create deployment target"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
