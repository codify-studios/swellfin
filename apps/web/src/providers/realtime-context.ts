import type { Centrifuge } from "centrifuge";
import { createContext, useContext } from "react";

type RealtimeContextValue = {
  client: Centrifuge;
  connection: Centrifuge["state"];
};

export const RealtimeContext = createContext<RealtimeContextValue | null>(null);

export function useRealtime(): RealtimeContextValue {
  const context = useContext(RealtimeContext);

  if (context === null) {
    throw new Error("useRealtime must be used within a RealtimeProvider");
  }

  return context;
}
