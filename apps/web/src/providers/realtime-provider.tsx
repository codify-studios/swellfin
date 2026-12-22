import { useEffect, useMemo, useSyncExternalStore } from "react";
import type { ReactNode } from "react";

import { realtime } from "@/lib/realtime";

import { RealtimeContext } from "./realtime-context";

type RealtimeProviderProps = {
  children: ReactNode;
};

function subscribe(onChange: () => void): () => void {
  realtime.on("connecting", onChange);
  realtime.on("connected", onChange);
  realtime.on("disconnected", onChange);

  return () => {
    realtime.off("connecting", onChange);
    realtime.off("connected", onChange);
    realtime.off("disconnected", onChange);
  };
}

function getSnapshot() {
  return realtime.state;
}

export function RealtimeProvider({ children }: RealtimeProviderProps) {
  const connection = useSyncExternalStore(subscribe, getSnapshot);

  useEffect(() => {
    const timer = window.setTimeout(() => {
      realtime.connect();
    }, 0);

    return () => {
      window.clearTimeout(timer);
      realtime.disconnect();
    };
  }, []);

  const value = useMemo(
    () => ({
      client: realtime,
      connection,
    }),
    [connection],
  );

  return <RealtimeContext.Provider value={value}>{children}</RealtimeContext.Provider>;
}
