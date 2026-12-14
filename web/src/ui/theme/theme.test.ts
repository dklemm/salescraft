// R-5.1.4: the theme follows the system unless one is chosen; the choice is kept in this browser and
// applied before first paint by /theme.js (boot.ts), which follows the same rule as theme.ts.
import { act, renderHook } from '@testing-library/react';
import fc from 'fast-check';

import { THEME_KEY, THEMES, applyTheme, parseTheme, readTheme, type Theme } from './theme';

const root = document.documentElement;

/** A fresh copy of theme.ts, without the choice an earlier test cached. */
async function freshTheme() {
  vi.resetModules();
  return import('./theme');
}

/** Runs the boot script as the page does, on a fresh module instance. */
async function runBoot(): Promise<string | null> {
  root.removeAttribute('data-theme');
  vi.resetModules();
  await import('./boot');
  return root.getAttribute('data-theme');
}

function store(value: string | null) {
  if (value === null) window.localStorage.removeItem(THEME_KEY);
  else window.localStorage.setItem(THEME_KEY, value);
}

const stored = fc.option(
  fc.oneof(fc.constantFrom('light', 'dark', 'system', 'Dark', ' light', 'LIGHT', '', 'null'), fc.string()),
  { nil: null },
);

describe('parseTheme', () => {
  it('pins light or dark and follows the system for anything else', () => {
    expect(THEMES.map(parseTheme)).toEqual(['system', 'light', 'dark']);
    fc.assert(
      fc.property(stored, (value) => {
        const theme = parseTheme(value);
        return value === 'light' || value === 'dark' ? theme === value : theme === 'system';
      }),
    );
  });
});

describe('boot.ts (/theme.js) and theme.ts', () => {
  it('agree for any stored value', async () => {
    await fc.assert(
      fc.asyncProperty(stored, async (value) => {
        store(value);
        const booted = await runBoot();
        root.removeAttribute('data-theme');
        applyTheme(readTheme());
        return booted === root.getAttribute('data-theme');
      }),
      { numRuns: 60 },
    );
  });

  it('agree when storage is blocked: both follow the system', async () => {
    store('dark');
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new DOMException('blocked', 'SecurityError');
    });
    expect(await runBoot()).toBeNull();
    expect(readTheme()).toBe('system');
  });
});

describe('applyTheme', () => {
  it('sets data-theme for light and dark and removes it for system', () => {
    for (const theme of ['light', 'dark'] as Theme[]) {
      applyTheme(theme);
      expect(root.getAttribute('data-theme')).toBe(theme);
    }
    applyTheme('system');
    expect(root.hasAttribute('data-theme')).toBe(false);
  });
});

describe('setTheme', () => {
  it('applies the choice and keeps it in this browser; system forgets it', async () => {
    const theme = await freshTheme();
    theme.setTheme('dark');
    expect(root.getAttribute('data-theme')).toBe('dark');
    expect(window.localStorage.getItem(THEME_KEY)).toBe('dark');
    expect(theme.getTheme()).toBe('dark');

    theme.setTheme('system');
    expect(root.hasAttribute('data-theme')).toBe(false);
    expect(window.localStorage.getItem(THEME_KEY)).toBeNull();
    expect(theme.getTheme()).toBe('system');
  });

  it('still applies the choice to the page when storage is blocked', async () => {
    const theme = await freshTheme();
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new DOMException('quota', 'QuotaExceededError');
    });
    theme.setTheme('light');
    expect(root.getAttribute('data-theme')).toBe('light');
    expect(theme.getTheme()).toBe('light');
  });

  it('starts from the stored choice', async () => {
    store('light');
    const theme = await freshTheme();
    expect(theme.getTheme()).toBe('light');
  });
});

describe('useTheme', () => {
  it('gives the theme in force and changes it', async () => {
    store('dark');
    const theme = await freshTheme();
    const { result } = renderHook(() => theme.useTheme());
    expect(result.current[0]).toBe('dark');

    act(() => {
      result.current[1]('light');
    });
    expect(result.current[0]).toBe('light');
    expect(root.getAttribute('data-theme')).toBe('light');
  });

  it('follows a choice made in another tab', async () => {
    const theme = await freshTheme();
    const { result, unmount } = renderHook(() => theme.useTheme());
    expect(result.current[0]).toBe('system');

    act(() => {
      window.dispatchEvent(new StorageEvent('storage', { key: THEME_KEY, newValue: 'dark' }));
    });
    expect(result.current[0]).toBe('dark');
    expect(root.getAttribute('data-theme')).toBe('dark');

    act(() => {
      window.dispatchEvent(new StorageEvent('storage', { key: 'crm.locale', newValue: 'fr' }));
    });
    expect(result.current[0]).toBe('dark');

    // storage.clear() elsewhere: back to the system.
    act(() => {
      window.dispatchEvent(new StorageEvent('storage', { key: null, newValue: null }));
    });
    expect(result.current[0]).toBe('system');

    // R-5.1.4: the choice applies to the browser's other open tabs, so the page follows it with no
    // component showing the theme (docs/SPEC.md R-5.1.4; this replaces the earlier expectation that
    // an unmounted page stays as it was), and getTheme reports it when a switch mounts later.
    unmount();
    window.dispatchEvent(new StorageEvent('storage', { key: THEME_KEY, newValue: 'light' }));
    expect(root.getAttribute('data-theme')).toBe('light');
    expect(theme.getTheme()).toBe('light');
  });

  it('follows another tab with no component subscribed at all', async () => {
    const theme = await freshTheme();
    expect(theme.getTheme()).toBe('system');
    window.dispatchEvent(new StorageEvent('storage', { key: THEME_KEY, newValue: 'dark' }));
    expect(root.getAttribute('data-theme')).toBe('dark');
    expect(theme.getTheme()).toBe('dark');

    const { result } = renderHook(() => theme.useTheme());
    expect(result.current[0]).toBe('dark');
    act(() => {
      window.dispatchEvent(new StorageEvent('storage', { key: THEME_KEY, newValue: null }));
    });
    expect(result.current[0]).toBe('system');
    expect(root.getAttribute('data-theme')).toBeNull();
  });
});
