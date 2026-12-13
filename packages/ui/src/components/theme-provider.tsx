import { createContext, useCallback, useContext, useEffect, useEffectEvent, useMemo, useState, type ReactNode } from "react";

import {
  applyTheme,
  prefersDark,
  readThemePreference,
  resolveTheme,
  THEME_CHANGE_EVENT,
  THEME_STORAGE_KEY,
  writeThemePreference,
  type ResolvedTheme,
  type ThemePreference,
} from "../lib/theme.ts";

type ThemeContextValue = {
  preference: ThemePreference;
  resolvedTheme: ResolvedTheme;
  setPreference: (preference: ThemePreference) => void;
};

const ThemeContext = createContext<ThemeContextValue | null>(null);

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [preference, setPreferenceState] = useState<ThemePreference>(readThemePreference);
  const [systemDark, setSystemDark] = useState<boolean>(prefersDark);
  const resolvedTheme = resolveTheme(preference, systemDark);

  const setPreference = useCallback((next: ThemePreference) => {
    setPreferenceState(next);
    applyTheme(next);
    writeThemePreference(next);
  }, []);

  const syncFromStorage = useEffectEvent(() => {
    const next = readThemePreference();
    const dark = prefersDark();

    setPreferenceState(next);
    setSystemDark(dark);
    applyTheme(next, dark);
  });

  const syncFromSystem = useEffectEvent((dark: boolean) => {
    setSystemDark(dark);
    applyTheme(preference, dark);
  });

  useEffect(() => {
    applyTheme(preference, systemDark);
  }, [preference, systemDark]);

  useEffect(() => {
    let query: MediaQueryList | null = null;

    try {
      query = window.matchMedia("(prefers-color-scheme: dark)");
    } catch {
      return;
    }

    const onSystemChange = (event: MediaQueryListEvent) => syncFromSystem(event.matches);

    const onStorage = (event: StorageEvent) => {
      if (event.key === THEME_STORAGE_KEY || event.key === null) {
        syncFromStorage();
      }
    };

    const onSameTabChange = () => syncFromStorage();

    const onPageShow = (event: PageTransitionEvent) => {
      if (event.persisted) {
        syncFromStorage();
      }
    };

    query.addEventListener("change", onSystemChange);
    window.addEventListener("storage", onStorage);
    window.addEventListener(THEME_CHANGE_EVENT, onSameTabChange);
    window.addEventListener("pageshow", onPageShow);

    return () => {
      query.removeEventListener("change", onSystemChange);
      window.removeEventListener("storage", onStorage);
      window.removeEventListener(THEME_CHANGE_EVENT, onSameTabChange);
      window.removeEventListener("pageshow", onPageShow);
    };
  }, []);

  const value = useMemo(() => ({ preference, resolvedTheme, setPreference }), [preference, resolvedTheme, setPreference]);

  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>;
}

export function useTheme() {
  const context = useContext(ThemeContext);

  if (context === null) {
    throw new Error("useTheme must be used within ThemeProvider");
  }

  return context;
}

