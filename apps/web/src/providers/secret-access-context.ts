import { createContext, useContext } from "react";

export type SecretAccess = {
  workspaceId: string | undefined;
  allowed: boolean;
  revoke: () => void;
};

export const SecretAccessContext = createContext<SecretAccess>({
  workspaceId: undefined,
  allowed: false,
  revoke: () => undefined,
});

export function useSecretAccess(): SecretAccess {
  return useContext(SecretAccessContext);
}
