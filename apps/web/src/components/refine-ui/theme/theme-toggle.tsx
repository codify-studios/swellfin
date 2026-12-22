import { Moon, Sun, Monitor } from "lucide-react";

import { useTheme, type Theme } from "@/components/refine-ui/theme/theme-context";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

type ThemeToggleProps = {
  className?: string;
};

const nextTheme: Record<Theme, Theme> = {
  light: "dark",
  dark: "system",
  system: "light",
};

export function ThemeToggle({ className }: ThemeToggleProps) {
  const { theme, setTheme } = useTheme();

  function cycleTheme() {
    setTheme(nextTheme[theme]);
  }

  return (
    <Button
      type="button"
      variant="outline"
      size="icon"
      onClick={cycleTheme}
      className={cn(
        "relative size-10 rounded-full",
        "border-sidebar-border bg-transparent",
        className,
      )}
    >
      <Sun
        aria-hidden="true"
        className={cn(
          "absolute size-[1.2rem]",
          "transition-all duration-200",
          theme === "light" ? "scale-100 rotate-0" : "scale-0 -rotate-90",
        )}
      />

      <Moon
        aria-hidden="true"
        className={cn(
          "absolute size-[1.2rem]",
          "transition-all duration-200",
          theme === "dark" ? "scale-100 rotate-0" : "scale-0 rotate-90",
        )}
      />

      <Monitor
        aria-hidden="true"
        className={cn(
          "absolute size-[1.2rem]",
          "transition-all duration-200",
          theme === "system" ? "scale-100" : "scale-0",
        )}
      />

      <span className="sr-only">
        Current theme: {theme}. Switch to {nextTheme[theme]}.
      </span>
    </Button>
  );
}
