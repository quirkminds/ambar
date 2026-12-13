import { DesktopIcon, MoonIcon, SunIcon } from "@phosphor-icons/react";
import { useEffect, useRef } from "react";

import { parseThemePreference, type ThemePreference } from "../lib/theme.ts";
import { cn } from "../lib/utils.ts";
import { MenuContent, type MenuContainer, MenuRadioGroup, MenuRadioItem, MenuRoot, MenuTrigger } from "./menu.tsx";
import { ThemeProvider, useTheme } from "./theme-provider.tsx";

const OPTIONS: { value: ThemePreference; label: string; icon: typeof SunIcon }[] = [
  { value: "system", label: "System", icon: DesktopIcon },
  { value: "light", label: "Light", icon: SunIcon },
  { value: "dark", label: "Dark", icon: MoonIcon },
];

export function ThemeMenuControl({ container }: { container?: MenuContainer }) {
  const { preference, setPreference } = useTheme();
  const triggerRef = useRef<HTMLButtonElement>(null);
  const landmarkRef = useRef<HTMLElement | null>(null);
  const current = OPTIONS.find((option) => option.value === preference) ?? OPTIONS[0]!;
  const Icon = current.icon;

  // Keep the portal inside the nearest landmark (header/aside) when no container is passed explicitly.
  useEffect(() => {
    if (container === undefined) {
      landmarkRef.current = triggerRef.current?.closest("header, aside") ?? null;
    }
  }, [container]);

  function change(next: string) {
    const parsed = parseThemePreference(next);

    if (parsed !== null) {
      setPreference(parsed);
    }
  }

  return (
    <MenuRoot>
      <MenuTrigger
        ref={triggerRef}
        aria-label={`Appearance: ${current.label}`}
        title={`Appearance: ${current.label}`}
        className={cn(
          "grid size-9 shrink-0 cursor-pointer place-items-center rounded-full border border-transparent text-foreground outline-hidden",
          "transition-colors hover:bg-foreground/8 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-solid focus-visible:outline-ring motion-reduce:transition-none",
        )}
      >
        <Icon weight="bold" aria-hidden className="size-4" />
      </MenuTrigger>
      <MenuContent align="end" container={container ?? landmarkRef}>
        <MenuRadioGroup value={preference} onValueChange={change}>
          {OPTIONS.map(({ value, label, icon: OptionIcon }) => (
            <MenuRadioItem key={value} value={value} closeOnClick>
              <OptionIcon weight="bold" aria-hidden />
              {label}
            </MenuRadioItem>
          ))}
        </MenuRadioGroup>
      </MenuContent>
    </MenuRoot>
  );
}

/** Standalone wrapper for Astro islands; stays synced with other providers via theme storage/events. */
export function ThemeMenu({ container }: { container?: MenuContainer }) {
  return (
    <ThemeProvider>
      <ThemeMenuControl container={container} />
    </ThemeProvider>
  );
}
