import type { CSSProperties } from "react";
import { Toaster as Sonner, type ToasterProps } from "sonner";

import { useTheme } from "@/components/refine-ui/theme/theme-context";

type ToastStyle = CSSProperties & Record<`--${string}`, string>;

const toastStyle: ToastStyle = {
  "--normal-bg": "var(--popover)",
  "--normal-text": "var(--popover-foreground)",
  "--normal-border": "var(--border)",
};

export function Toaster(props: ToasterProps) {
  const { theme } = useTheme();

  return <Sonner theme={theme} className="toaster group" style={toastStyle} {...props} />;
}
