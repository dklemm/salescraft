import fc from 'fast-check';

import {
  createSequenceMatcher,
  isApplePlatform,
  isInOverlay,
  isPaletteChord,
  isTyping,
  keycap,
  plainKey,
  SEQUENCE_WINDOW_MS,
  type Shortcut,
} from './shortcuts';

const KEYS = ['g', 'm', 'h', '?', 'x'] as const;
const key = fc.constantFrom(...KEYS);
const sequences = fc.uniqueArray(fc.array(key, { minLength: 1, maxLength: 3 }), {
  minLength: 1,
  maxLength: 5,
  selector: (s) => s.join(' '),
});
interface Press {
  key: string;
  gap: number;
  typing: boolean;
}
const press = fc.record({
  key,
  gap: fc.integer({ min: 0, max: 2 * SEQUENCE_WINDOW_MS }),
  typing: fc.boolean(),
});

function run(seqs: readonly Shortcut[], presses: readonly Press[]) {
  const matcher = createSequenceMatcher(seqs);
  let time = 0;
  return presses.map((p) => {
    time += p.gap;
    return matcher.feed(p.key, time, p.typing);
  });
}

describe('the sequence matcher', () => {
  it('never fires while typing', () => {
    fc.assert(
      fc.property(sequences, fc.array(press, { maxLength: 40 }), (seqs, presses) => {
        run(seqs, presses).forEach((fired, i) => {
          if (presses[i]?.typing === true) expect(fired).toBeUndefined();
        });
      }),
    );
  });

  it('fires only for a sequence just pressed in full, each key within the window, none while typing', () => {
    fc.assert(
      fc.property(sequences, fc.array(press, { maxLength: 40 }), (seqs, presses) => {
        run(seqs, presses).forEach((fired, i) => {
          if (fired === undefined) return;
          const sequence = seqs[fired] ?? [];
          const last = presses.slice(i + 1 - sequence.length, i + 1);
          expect(last.map((p) => p.key)).toEqual(sequence);
          expect(last.every((p) => !p.typing)).toBe(true);
          expect(last.slice(1).every((p) => p.gap <= SEQUENCE_WINDOW_MS)).toBe(true);
        });
      }),
    );
  });

  it('fires a sequence once, as its last key is pressed in time', () => {
    fc.assert(
      fc.property(
        fc.array(key, { minLength: 1, maxLength: 4 }),
        fc.array(fc.integer({ min: 0, max: SEQUENCE_WINDOW_MS }), { minLength: 4, maxLength: 4 }),
        (sequence, gaps) => {
          const presses = sequence.map((k, i) => ({ key: k, gap: gaps[i] ?? 0, typing: false }));
          expect(run([sequence], presses)).toEqual([...sequence.slice(1).map(() => undefined), 0]);
          // Pressed twice in a row it fires twice, once for each time.
          expect(run([sequence], [...presses, ...presses]).filter((f) => f === 0)).toHaveLength(2);
        },
      ),
    );
  });

  it('does not fire when a key comes after the window', () => {
    fc.assert(
      fc.property(fc.integer({ min: SEQUENCE_WINDOW_MS + 1, max: 10 * SEQUENCE_WINDOW_MS }), (late) => {
        const presses = [
          { key: 'g', gap: 5, typing: false },
          { key: 'm', gap: late, typing: false },
        ];
        expect(run([['g', 'm']], presses)).toEqual([undefined, undefined]);
      }),
    );
  });

  it('forgets the keys before a key typed in a field', () => {
    const presses = [
      { key: 'g', gap: 5, typing: false },
      { key: 'g', gap: 5, typing: true },
      { key: 'm', gap: 5, typing: false },
    ];
    expect(run([['g', 'm']], presses)).toEqual([undefined, undefined, undefined]);
  });

  it('starts again from a key that leads nowhere after the keys before it', () => {
    // `g g m`: the second g restarts the sequence rather than ending it.
    const presses = ['g', 'g', 'm'].map((k) => ({ key: k, gap: 10, typing: false }));
    expect(run([['g', 'm']], presses)).toEqual([undefined, undefined, 0]);
    // `g ?`: `?` alone is a shortcut of its own.
    const help = ['g', '?'].map((k) => ({ key: k, gap: 10, typing: false }));
    expect(run([['g', 'm'], ['?']], help)).toEqual([undefined, 1]);
  });

  it('fires the shorter of two sequences when one starts the other', () => {
    const presses = ['g', 'm'].map((k) => ({ key: k, gap: 10, typing: false }));
    expect(run([['g'], ['g', 'm']], presses)).toEqual([0, undefined]);
  });

  it('ignores an empty sequence and a clock that goes back', () => {
    expect(run([[]], [{ key: 'g', gap: 0, typing: false }])).toEqual([undefined]);
    const matcher = createSequenceMatcher([['g', 'm']]);
    expect(matcher.feed('g', 100, false)).toBeUndefined();
    expect(matcher.feed('m', 50, false)).toBeUndefined();
  });

  it('forgets the keys pressed so far on reset', () => {
    const matcher = createSequenceMatcher([['g', 'm']]);
    matcher.feed('g', 0, false);
    matcher.reset();
    expect(matcher.feed('m', 10, false)).toBeUndefined();
  });
});

describe('typing', () => {
  function inside(html: string, selector: string) {
    document.body.innerHTML = html;
    return document.body.querySelector(selector);
  }

  it.each([
    ['<input id="t" />', '#t'],
    ['<textarea id="t"></textarea>', '#t'],
    ['<select id="t"></select>', '#t'],
    ['<div contenteditable="true"><p id="t">x</p></div>', '#t'],
    ['<div contenteditable=""><span id="t">x</span></div>', '#t'],
    // A Radix Select's trigger: a button that takes typeahead while closed.
    ['<button id="t" role="combobox">Country</button>', '#t'],
    ['<div role="textbox" id="t">x</div>', '#t'],
    ['<div role="searchbox"><span id="t">x</span></div>', '#t'],
    ['<div role="spinbutton" id="t">1</div>', '#t'],
  ])('is typing in %s', (html, selector) => {
    expect(isTyping(inside(html, selector))).toBe(true);
  });

  it.each([
    ['<button id="t">Go</button>', '#t'],
    ['<div contenteditable="false"><span id="t">x</span></div>', '#t'],
  ])('is not typing in %s', (html, selector) => {
    expect(isTyping(inside(html, selector))).toBe(false);
  });

  it('is not typing on the page or outside the document', () => {
    expect(isTyping(document.body)).toBe(false);
    expect(isTyping(null)).toBe(false);
    expect(isTyping(window)).toBe(false);
  });

  it('knows an open overlay from the page', () => {
    expect(isInOverlay(inside('<div role="dialog"><button id="t">x</button></div>', '#t'))).toBe(true);
    expect(isInOverlay(inside('<div role="menu"><div id="t">x</div></div>', '#t'))).toBe(true);
    expect(isInOverlay(inside('<main><button id="t">x</button></main>', '#t'))).toBe(false);
    expect(isInOverlay(null)).toBe(false);
  });
});

describe('keys', () => {
  const none = { ctrlKey: false, metaKey: false, altKey: false, shiftKey: false };

  it('reads a plain key, lower case under Caps Lock, and nothing with a modifier but Shift', () => {
    expect(plainKey({ ...none, key: 'g' })).toBe('g');
    expect(plainKey({ ...none, key: 'G' })).toBe('g');
    expect(plainKey({ ...none, key: 'G', shiftKey: true })).toBe('G');
    expect(plainKey({ ...none, key: '?', shiftKey: true })).toBe('?');
    expect(plainKey({ ...none, key: 'Escape' })).toBe('Escape');
    expect(plainKey({ ...none, key: 'g', ctrlKey: true })).toBeUndefined();
    expect(plainKey({ ...none, key: 'g', metaKey: true })).toBeUndefined();
    expect(plainKey({ ...none, key: 'g', altKey: true })).toBeUndefined();
  });

  it('knows Apple platforms by their user agent', () => {
    expect(isApplePlatform('Mozilla/5.0 (Macintosh; Intel Mac OS X 14_5) AppleWebKit/605.1.15')).toBe(true);
    expect(isApplePlatform('Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X)')).toBe(true);
    expect(isApplePlatform('Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36')).toBe(false);
    expect(isApplePlatform('Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36')).toBe(false);
  });

  it('opens the palette with ⌘K on Apple platforms and Ctrl+K elsewhere, only', () => {
    expect(isPaletteChord({ ...none, key: 'k', metaKey: true }, true)).toBe(true);
    expect(isPaletteChord({ ...none, key: 'K', metaKey: true }, true)).toBe(true);
    expect(isPaletteChord({ ...none, key: 'k', ctrlKey: true }, true)).toBe(false);
    expect(isPaletteChord({ ...none, key: 'k', ctrlKey: true }, false)).toBe(true);
    expect(isPaletteChord({ ...none, key: 'k', metaKey: true }, false)).toBe(false);
    expect(isPaletteChord({ ...none, key: 'k', ctrlKey: true, shiftKey: true }, false)).toBe(false);
    expect(isPaletteChord({ ...none, key: 'k', ctrlKey: true, altKey: true }, false)).toBe(false);
    expect(isPaletteChord({ ...none, key: 'j', ctrlKey: true }, false)).toBe(false);
  });

  it('shows letters as capitals and other keys as they are', () => {
    expect(keycap('g')).toBe('G');
    expect(keycap('?')).toBe('?');
    expect(keycap('Escape')).toBe('Escape');
  });
});
