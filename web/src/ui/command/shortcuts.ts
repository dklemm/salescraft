// Keyboard shortcuts (docs/proposals/design-system.md §3.2, docs/SPEC.md §4.2): sequences of plain keys
// (`g` then `m`, or `?` alone), matched by one small state machine that knows nothing of the DOM, and the
// few DOM questions around it (is the person typing? which modifier does this platform use?).

/** A shortcut: the keys pressed one after the other, each as `KeyboardEvent.key` gives it (`g`, `?`). */
export type Shortcut = readonly string[];

/** How long after one key of a sequence the next may come, in milliseconds. */
export const SEQUENCE_WINDOW_MS = 1000;

export interface SequenceMatcher {
  /**
   * One key, pressed at `time` (ms). Returns the index of the sequence it completes, if any. A key
   * pressed while typing completes nothing and forgets the keys before it.
   */
  feed(key: string, time: number, typing: boolean): number | undefined;
  /** Forgets the keys pressed so far. */
  reset(): void;
}

function startsWith(sequence: Shortcut, keys: readonly string[]): boolean {
  return keys.length <= sequence.length && keys.every((key, i) => sequence[i] === key);
}

/**
 * Matches key presses against the sequences. Each key of a sequence must follow the one before within
 * the window; a sequence fires once, as its last key is pressed, and the keys start over. When the
 * keys so far lead nowhere, the last key alone may start (or be) a sequence. Where one sequence is the
 * start of another, the shorter fires.
 */
export function createSequenceMatcher(
  sequences: readonly Shortcut[],
  windowMs: number = SEQUENCE_WINDOW_MS,
): SequenceMatcher {
  let pressed: string[] = [];
  let last = Number.NEGATIVE_INFINITY;

  const usable = sequences.map((sequence) => sequence.length > 0);
  const exact = (keys: readonly string[]) =>
    sequences.findIndex((s, i) => usable[i] === true && s.length === keys.length && startsWith(s, keys));
  const leads = (keys: readonly string[]) =>
    sequences.some((s, i) => usable[i] === true && startsWith(s, keys));

  return {
    feed(key, time, typing) {
      if (typing) {
        pressed = [];
        return undefined;
      }
      const within = time - last <= windowMs && time >= last;
      last = time;
      for (const keys of within && pressed.length > 0 ? [[...pressed, key], [key]] : [[key]]) {
        const done = exact(keys);
        if (done >= 0) {
          pressed = [];
          return done;
        }
        if (leads(keys)) {
          pressed = keys;
          return undefined;
        }
      }
      pressed = [];
      return undefined;
    },
    reset() {
      pressed = [];
    },
  };
}

/**
 * Whether a key pressed with this target is typing: in an input, textarea or select, in editable
 * content, or in a widget ARIA marks as taking text or typeahead (a combobox such as our Select's
 * button, a textbox, a searchbox, a spinbutton). Shortcuts never act then.
 */
export function isTyping(target: EventTarget | null): boolean {
  if (!(target instanceof Element)) return false;
  // jsdom has no isContentEditable; the attribute says the same.
  return (
    target.closest(
      'input, textarea, select, [contenteditable]:not([contenteditable="false"]), ' +
        '[role="combobox"], [role="textbox"], [role="searchbox"], [role="spinbutton"]',
    ) !== null
  );
}

/**
 * Whether the target is inside an open overlay (a dialog, a menu, a listbox): its keys are its own,
 * and the page's shortcuts wait until it is closed.
 */
export function isInOverlay(target: EventTarget | null): boolean {
  if (!(target instanceof Element)) return false;
  return target.closest('[role="dialog"], [role="alertdialog"], [role="menu"], [role="listbox"]') !== null;
}

/** The key a plain key press stands for, or undefined when a modifier other than Shift is held. */
export function plainKey(event: Pick<KeyboardEvent, 'key' | 'ctrlKey' | 'metaKey' | 'altKey' | 'shiftKey'>) {
  if (event.ctrlKey || event.metaKey || event.altKey) return undefined;
  // Caps Lock gives `G` for `g`; with Shift held the capital is meant.
  return event.key.length === 1 && !event.shiftKey ? event.key.toLowerCase() : event.key;
}

/** Whether the platform's modifier is ⌘ (Apple) rather than Ctrl, from the browser's user agent. */
export function isApplePlatform(userAgent: string): boolean {
  return /Mac|iPhone|iPad|iPod/.test(userAgent);
}

/** Whether the key press is the palette's chord: ⌘K on Apple platforms, Ctrl+K elsewhere. */
export function isPaletteChord(
  event: Pick<KeyboardEvent, 'key' | 'ctrlKey' | 'metaKey' | 'altKey' | 'shiftKey'>,
  apple: boolean,
): boolean {
  const mod = apple ? event.metaKey && !event.ctrlKey : event.ctrlKey && !event.metaKey;
  return mod && !event.altKey && !event.shiftKey && event.key.toLowerCase() === 'k';
}

/** A key as its keycap shows it: letters in capitals, anything else as it is. */
export function keycap(key: string): string {
  return key.length === 1 ? key.toUpperCase() : key;
}
