import { Moon, Sun, Monitor, ChevronDown, Check } from "lucide-react";
import type { ReactNode } from "react";

import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { cn } from "@/lib/utils";

import { useTheme, type Theme } from "./theme-context";

type ThemeOption = {
  value: Theme;
  label: string;
  icon: ReactNode;
};

const themeOptions: ThemeOption[] = [
  {
    value: "light",
    label: "Light",
    icon: <Sun className="size-4" />,
  },
  {
    value: "dark",
    label: "Dark",
    icon: <Moon className="size-4" />,
  },
  {
    value: "system",
    label: "System",
    icon: <Monitor className="size-4" />,
  },
];

export function ThemeSelect() {
  const { theme, setTheme } = useTheme();

  const currentTheme = themeOptions.find((option) => option.value === theme);

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            variant="ghost"
            size="lg"
            className={cn(
              "w-full justify-between px-3 text-left",
              "text-sm font-normal text-foreground",
              "hover:bg-accent hover:text-accent-foreground",
              "focus-visible:outline-none",
              "focus-visible:ring-2 focus-visible:ring-ring",
            )}
          />
        }
      >
        <div className="flex items-center gap-2">
          {currentTheme?.icon}
          <span>{currentTheme?.label}</span>
        </div>

        <ChevronDown className="size-4 opacity-50" />
      </DropdownMenuTrigger>

      <DropdownMenuContent align="end" className="min-w-40 space-y-1">
        {themeOptions.map((option) => {
          const isSelected = theme === option.value;

          return (
            <DropdownMenuItem
              key={option.value}
              onClick={() => setTheme(option.value)}
              className={cn("relative flex cursor-pointer items-center gap-2 pr-8", {
                "bg-accent text-accent-foreground": isSelected,
              })}
            >
              {option.icon}
              <span>{option.label}</span>

              {isSelected && <Check className="absolute right-2 size-4 text-primary" />}
            </DropdownMenuItem>
          );
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
