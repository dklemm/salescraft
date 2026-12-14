// The theme choice (docs/SPEC.md R-5.1.4): follow the system, or pin light or dark. The choice is kept
// in this browser's localStorage (docs/assumptions/design-system.md#a3), like the locale before
// sign-in. `system` sets no data-theme on <html>, so tokens.css follows the operating system live.
//
// /theme.js (boot.ts) applies the stored choice before first paint with the same rule as parseTheme;
// theme.test.ts runs both on arbitrary stored values.
import { useSyncExternalStore } from 'react';

export type Theme = 'system' | 'light' | 'dark';

export const THEMES: readonly Theme[] = ['system', 'light', 'dark'];

/** The localStorage key; boot.ts reads the same one. */
export const THEME_KEY = 'crm.theme';

/** A stored value as a theme: anything but "light" or "dark" (missing, unknown, legacy) is system. */
export function parseTheme(value: string | null | undefined): Theme {
  return value === 'light' || value === 'dark' ? value : 'system';
}

/** The stored choice; system when storage is unavailable (blocked, private mode). */
export function readTheme(): Theme {
  try {
    return parseTheme(window.localStorage.getItem(THEME_KEY));
  } catch {
    return 'system';
  }
}

/** Sets or clears data-theme on <html>, which pins color-scheme (tokens.css). */
export function applyTheme(theme: Theme, root: HTMLElement = document.documentElement): void {
  if (theme === 'system') root.removeAttribute('data-theme');
  else root.setAttribute('data-theme', theme);
}

let current: Theme | undefined;
const listeners = new Set<() => void>();

/** The theme in force on this page. */
export function getTheme(): Theme {
  current ??= readTheme();
  return current;
}

function update(theme: Theme): void {
  current = theme;
  applyTheme(theme);
  for (const listener of listeners) listener();
}

/**
 * Chooses a theme: applies it at once and keeps it in this browser (system removes the stored
 * value). When storage is unavailable the choice still holds for this page.
 */
export function setTheme(theme: Theme): void {
  try {
    if (theme === 'system') window.localStorage.removeItem(THEME_KEY);
    else window.localStorage.setItem(THEME_KEY, theme);
  } catch {
    // Storage blocked: the theme applies to this page only.
  }
  update(theme);
}

// A choice made in another tab of this browser applies here too (R-5.1.4), whether or not a
// component is showing the theme: the listener is installed once, when this module loads (main.tsx
// imports it at start), and lives as long as the page.
function onStorage(event: StorageEvent): void {
  if (event.key === THEME_KEY || event.key === null) update(parseTheme(event.newValue));
}
window.addEventListener('storage', onStorage);

/** Calls the listener whenever the theme changes (here or in another tab); returns the unsubscribe. */
export function subscribeTheme(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/** The theme in force and the function to choose another, for the theme switch. */
export function useTheme(): [Theme, (theme: Theme) => void] {
  const theme = useSyncExternalStore(subscribeTheme, getTheme, () => 'system' as const);
  return [theme, setTheme];
}
