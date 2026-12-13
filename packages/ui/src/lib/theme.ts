import { readItem, writeItem } from "./storage.ts";

export const THEME_STORAGE_KEY = "ambar.theme";

export const THEME_PARAM = "theme";

export const THEME_CHANGE_EVENT = "ambar:theme";

export type ThemePreference = "system" | "light" | "dark";

export type ResolvedTheme = "light" | "dark";

export function parseThemePreference(value: string | null): ThemePreference | null {
  if (value === "light" || value === "dark" || value === "system") {
    return value;
  }

  return null;
}

export function readThemeCookie(): ThemePreference | null {
  try {
    for (const part of document.cookie.split(";")) {
      const [name, ...rest] = part.trim().split("=");

      if (name === THEME_STORAGE_KEY) {
        return parseThemePreference(decodeURIComponent(rest.join("=")));
      }
    }
  } catch {
    // Document or cookies can be unavailable in non-browser or restricted contexts.
  }

  return null;
}

export function writeThemeCookie(preference: ThemePreference) {
  try {
    const host = window.location.hostname;
    const domain = host === "ambar.page" || host.endsWith(".ambar.page") ? "; Domain=.ambar.page; Secure" : "";

    document.cookie = `${THEME_STORAGE_KEY}=${preference}; Path=/; Max-Age=31536000; SameSite=Lax${domain}`;
  } catch {
    // Ignore when document/cookies are unavailable.
  }
}

export function readThemePreference(): ThemePreference {
  const fromCookie = readThemeCookie();

  if (fromCookie !== null) {
    return fromCookie;
  }

  return parseThemePreference(readItem(THEME_STORAGE_KEY)) ?? "system";
}

export function writeThemePreference(preference: ThemePreference) {
  writeItem(THEME_STORAGE_KEY, preference);
  writeThemeCookie(preference);

  try {
    window.dispatchEvent(new Event(THEME_CHANGE_EVENT));
  } catch {
    // Non-browser environment.
  }
}

export function prefersDark(): boolean {
  try {
    return window.matchMedia("(prefers-color-scheme: dark)").matches;
  } catch {
    return false;
  }
}

export function resolveTheme(preference: ThemePreference, dark = prefersDark()): ResolvedTheme {
  return preference === "dark" || (preference === "system" && dark) ? "dark" : "light";
}

export function isDarkDocument(): boolean {
  try {
    return document.documentElement.classList.contains("dark");
  } catch {
    return false;
  }
}

export function applyTheme(preference: ThemePreference, dark = prefersDark()): ResolvedTheme {
  const resolved = resolveTheme(preference, dark);

  try {
    const isDark = resolved === "dark";

    document.documentElement.classList.toggle("dark", isDark);
    document.documentElement.style.colorScheme = resolved;
    document.querySelector('meta[name="theme-color"]')?.setAttribute("content", isDark ? "#141414" : "#ffffff");
  } catch {
    // Non-browser environment.
  }

  return resolved;
}

/** Appends ?theme= when handing off across origins so light/dark choice travels with the visitor. */
export function withThemeParam(href: string, preference = readThemePreference()): string {
  try {
    const url = new URL(href, window.location.href);

    url.searchParams.set(THEME_PARAM, preference);

    return url.toString();
  } catch {
    return href;
  }
}
