import { State } from "centrifuge";
import { LoaderCircleIcon } from "lucide-react";
import { useEffect, useId, useRef, useState, type FormEvent } from "react";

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
  encodeSecretValue,
  isSecretAccessError,
  MAX_SECRET_BYTES,
  SECRET_NAME_PATTERN,
  secretErrorMessage,
  writeSecret,
  type SecretAction,
  type SecretMetadata,
  type SecretScope,
} from "@/lib/secrets";
import { useRealtime } from "@/providers/realtime-context";
import { useSecretAccess } from "@/providers/secret-access-context";

type SecretActionDialogProps = {
  scope: SecretScope;
  action: SecretAction;
  currentSecret: SecretMetadata | undefined;
  disabled: boolean;
  canDelete: boolean;
  onClose: () => void;
  onCommitted: (message: string) => void;
  onSettled: () => void;
};

const titles = {
  create: "Create secret",
  replace: "Replace secret value",
  disable: "Disable secret",
  enable: "Enable secret",
  delete: "Permanently delete secret",
  versions: "Secret versions",
};

const descriptions = {
  create: "Create a write-only secret in this scope. Stored values cannot be displayed.",
  replace: "Save a new encrypted version. Existing versions are retained until permanent deletion.",
  disable: "Disable this secret without deleting its encrypted versions.",
  enable: "Enable this secret again without changing its stored versions.",
  delete:
    "Permanently remove every encrypted version of this secret. Audit history is retained. This cannot be undone.",
  versions: "View version metadata.",
};

const messages = {
  create: "Secret created.",
  replace: "New secret version saved.",
  disable: "Secret disabled.",
  enable: "Secret enabled.",
  delete: "Secret permanently deleted.",
  versions: "",
};

const labels = {
  create: "Create secret",
  replace: "Save new version",
  disable: "Disable secret",
  enable: "Enable secret",
  delete: "Delete permanently",
  versions: "Close",
};

export function SecretActionDialog({
  scope,
  action,
  currentSecret,
  disabled,
  canDelete,
  onClose,
  onCommitted,
  onSettled,
}: SecretActionDialogProps) {
  const { client } = useRealtime();
  const access = useSecretAccess();

  const nameId = useId();
  const valueId = useId();
  const emptyId = useId();
  const confirmationId = useId();
  const pendingRef = useRef(false);
  const mounted = useRef(true);

  const [name, setName] = useState("");
  const [confirmation, setConfirmation] = useState("");
  const [multiline, setMultiline] = useState(false);
  const [valueBytes, setValueBytes] = useState(0);
  const [allowEmpty, setAllowEmpty] = useState(false);
  const [pending, setPending] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  const original = action.kind === "create" ? undefined : action.secret;
  const hasValue = action.kind === "create" || action.kind === "replace";
  const isDelete = action.kind === "delete";
  const stale =
    original !== undefined &&
    (!currentSecret ||
      original.updatedAt !== currentSecret.updatedAt ||
      original.latestVersion !== currentSecret.latestVersion ||
      original.disabledAt !== currentSecret.disabledAt);

  const valid =
    (action.kind !== "create" || SECRET_NAME_PATTERN.test(name)) &&
    (!hasValue || (valueBytes <= MAX_SECRET_BYTES && (valueBytes > 0 || allowEmpty))) &&
    (!isDelete || (canDelete && original?.disabledAt !== null && confirmation === original?.name));

  const canSubmit =
    access.allowed &&
    access.workspaceId === scope.workspaceId &&
    !disabled &&
    !pending &&
    !stale &&
    valid &&
    action.kind !== "versions";

  const changeValueMode = () => {
    setMultiline((previous) => !previous);
    setValueBytes(0);
    setAllowEmpty(false);
  };

  const handleOpenChange = (nextOpen: boolean) => {
    if (!nextOpen && !pendingRef.current) {
      onClose();
    }
  };

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();

    if (!canSubmit || pendingRef.current || client.state !== State.Connected) {
      return;
    }

    const field = event.currentTarget.elements.namedItem("secretValue");
    let valueBase64 = "";

    // The value lives in an uncontrolled field only; never in a React state,
    // React Query mutation variable, browser storage, or notification.
    if (hasValue) {
      if (!(field instanceof HTMLInputElement || field instanceof HTMLTextAreaElement)) {
        return;
      }

      try {
        if (field.value === "" && !allowEmpty) {
          return;
        }

        valueBase64 = encodeSecretValue(field.value);
      } catch {
        setErrorMessage("The value exceeds the permitted UTF-8 byte limit.");
        return;
      } finally {
        field.value = "";
        setValueBytes(0);
        setAllowEmpty(false);
      }
    }

    pendingRef.current = true;
    setPending(true);
    setErrorMessage(null);

    try {
      await writeSecret(client, scope, action, isDelete ? confirmation : name, valueBase64);

      if (mounted.current) {
        onCommitted(messages[action.kind]);
      }
    } catch (error) {
      if (isSecretAccessError(error)) {
        access.revoke();
      }

      if (mounted.current) {
        setErrorMessage(secretErrorMessage(error));
      }
    } finally {
      valueBase64 = "";
      pendingRef.current = false;
      onSettled();

      if (mounted.current) {
        setPending(false);
      }
    }
  };

  return (
    <Dialog open onOpenChange={handleOpenChange}>
      <DialogContent
        className="max-h-[90vh] overflow-y-auto rounded-lg sm:max-w-lg"
        showCloseButton={!pending}
      >
        <DialogHeader>
          <DialogTitle>{titles[action.kind]}</DialogTitle>
          <DialogDescription>{descriptions[action.kind]}</DialogDescription>
        </DialogHeader>

        <form
          autoComplete="off"
          className="space-y-5"
          onSubmit={(event) => {
            void handleSubmit(event);
          }}
        >
          {action.kind === "create" ? (
            <div className="space-y-2">
              <Label htmlFor={nameId}>Name</Label>
              <Input
                id={nameId}
                value={name}
                placeholder="DATABASE_PASSWORD"
                required
                maxLength={128}
                disabled={pending || disabled}
                spellCheck={false}
                autoComplete="off"
                onChange={(event) => setName(event.target.value)}
                aria-describedby={`${nameId}-hint`}
              />
              <p id={`${nameId}-hint`} className="text-xs text-muted-foreground">
                Uppercase letters, digits and underscores. The first character cannot be a digit.
              </p>
            </div>
          ) : original ? (
            <div className="space-y-1 rounded-md border bg-muted/30 p-3">
              <p className="font-mono text-sm break-all">{original.name}</p>
              <p className="text-xs text-muted-foreground">
                Current version: {original.latestVersion}
              </p>
            </div>
          ) : null}

          {hasValue && (
            <div className="space-y-3">
              <div className="flex items-center justify-between gap-2">
                <Label htmlFor={valueId}>New value</Label>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  disabled={pending || disabled}
                  onClick={changeValueMode}
                >
                  {multiline ? "Use hidden single-line input" : "Use multiline input"}
                </Button>
              </div>

              {multiline ? (
                <Textarea
                  key="multiline"
                  id={valueId}
                  name="secretValue"
                  rows={5}
                  disabled={pending || disabled || stale}
                  spellCheck={false}
                  autoComplete="off"
                  aria-describedby={`${valueId}-hint`}
                  onChange={(event) => {
                    const bytes = new TextEncoder().encode(event.target.value);
                    setValueBytes(bytes.length);
                    setAllowEmpty(false);
                    bytes.fill(0);
                  }}
                />
              ) : (
                <Input
                  key="single-line"
                  id={valueId}
                  name="secretValue"
                  type="password"
                  disabled={pending || disabled || stale}
                  spellCheck={false}
                  autoComplete="new-password"
                  aria-describedby={`${valueId}-hint`}
                  onChange={(event) => {
                    const bytes = new TextEncoder().encode(event.target.value);
                    setValueBytes(bytes.length);
                    setAllowEmpty(false);
                    bytes.fill(0);
                  }}
                />
              )}

              <p id={`${valueId}-hint`} className="text-xs text-muted-foreground">
                {multiline
                  ? "Multiline input is visible while typing. Switching input modes clears the input. "
                  : ""}
                {valueBytes.toLocaleString()} / {MAX_SECRET_BYTES.toLocaleString()} UTF-8 bytes. The
                input is cleared when submitted.
              </p>

              {valueBytes === 0 && (
                <div className="flex items-center gap-2">
                  <input
                    id={emptyId}
                    type="checkbox"
                    checked={allowEmpty}
                    disabled={pending || disabled}
                    onChange={(event) => setAllowEmpty(event.target.checked)}
                  />
                  <Label htmlFor={emptyId}>Intentionally save an empty value</Label>
                </div>
              )}
            </div>
          )}

          {isDelete && original && (
            <div className="space-y-2">
              <Label htmlFor={confirmationId}>Type the exact secret name to confirm</Label>
              <Input
                id={confirmationId}
                value={confirmation}
                disabled={pending || disabled || stale}
                autoComplete="off"
                spellCheck={false}
                onChange={(event) => setConfirmation(event.target.value)}
              />
            </div>
          )}

          {stale && !pending && (
            <p
              role="alert"
              className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-destructive"
            >
              This secret changed while the dialog was open. Close it and load the latest metadata.
            </p>
          )}

          {errorMessage && (
            <p
              role="alert"
              className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-destructive"
            >
              {errorMessage}
            </p>
          )}

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={pending}
              onClick={onClose}
              className="rounded-md"
            >
              Cancel
            </Button>
            <Button
              type="submit"
              variant={isDelete ? "destructive" : "default"}
              disabled={!canSubmit}
              className="rounded-md"
            >
              {pending && <LoaderCircleIcon className="size-4 animate-spin" />}
              {pending ? "Saving..." : labels[action.kind]}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
