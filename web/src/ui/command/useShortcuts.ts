import { useEffect, useRef } from 'react';

import { createSequenceMatcher, isInOverlay, isTyping, plainKey, type Shortcut } from './shortcuts';

const MODIFIERS = new Set(['Shift', 'Control', 'Meta', 'Alt', 'AltGraph', 'CapsLock']);

export interface ShortcutBinding {
  /** The plain keys, one after the other (`['g', 'm']`, `['?']`); a modifier other than Shift never matches. */
  keys: Shortcut;
  run: () => void;
}

/**
 * Binds key sequences on the whole page while mounted: each key within a second of the one before,
 * never while typing in a field or editable content, never while an overlay (dialog, menu, listbox) has
 * the focus, never on a held key's repeats. A key that completes a sequence is not given to the page.
 */
export function useShortcuts(bindings: readonly ShortcutBinding[]): void {
  const latest = useRef(bindings);
  useEffect(() => {
    latest.current = bindings;
  });
  const signature = bindings.map((b) => JSON.stringify(b.keys)).join('\n');

  useEffect(() => {
    const sequences = signature === '' ? [] : signature.split('\n').map((s) => JSON.parse(s) as string[]);
    const matcher = createSequenceMatcher(sequences);
    function onKeyDown(event: KeyboardEvent) {
      // Shift on its way to `?` is no key of its own.
      if (MODIFIERS.has(event.key)) return;
      const key = plainKey(event);
      if (key === undefined || event.repeat || event.isComposing || event.defaultPrevented) {
        matcher.reset();
        return;
      }
      const typing = isTyping(event.target) || isInOverlay(event.target);
      const index = matcher.feed(key, event.timeStamp, typing);
      if (index === undefined) return;
      event.preventDefault();
      latest.current[index]?.run();
    }
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [signature]);
}
