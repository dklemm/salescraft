// docs/SPEC.md R-5.1.18: keyboard triage's current lead. `j`/`k` stay inside the list; a lead leaving it
// hands its place to the one that took it, never to a lead that is not listed.
import fc from 'fast-check';

import { follow, step } from './triage';

const ids = fc.uniqueArray(fc.uuid(), { maxLength: 30 });

describe('step', () => {
  it('always lands on a listed lead, or none when the list is empty', () => {
    fc.assert(
      fc.property(
        ids,
        fc.option(fc.uuid(), { nil: null }),
        fc.integer({ min: -40, max: 40 }),
        (list, current, delta) => {
          const next = step(list, current, delta);
          if (list.length === 0) expect(next).toBeNull();
          else expect(list).toContain(next);
        },
      ),
    );
  });

  it('moves by delta and stops at either end', () => {
    fc.assert(
      fc.property(
        ids.filter((l) => l.length > 0),
        fc.nat(),
        fc.integer({ min: -40, max: 40 }),
        (list, pick, delta) => {
          const at = pick % list.length;
          const next = step(list, list[at] ?? null, delta);
          expect(list.indexOf(next ?? '')).toBe(Math.min(Math.max(at + delta, 0), list.length - 1));
        },
      ),
    );
  });

  it('starts at the first going down and at the last going up', () => {
    expect(step(['a', 'b', 'c'], null, 1)).toBe('a');
    expect(step(['a', 'b', 'c'], null, -1)).toBe('c');
    expect(step(['a', 'b', 'c'], 'gone', 1)).toBe('a');
  });
});

describe('follow', () => {
  it('keeps a lead that is still listed', () => {
    fc.assert(
      fc.property(
        ids.filter((l) => l.length > 0),
        fc.nat(),
        (list, pick) => {
          const current = list[pick % list.length] ?? null;
          expect(follow(list, list, current)).toBe(current);
        },
      ),
    );
  });

  it('gives a lead that left the list the place of the one that took it, else none', () => {
    fc.assert(
      fc.property(
        ids.filter((l) => l.length > 0),
        fc.nat(),
        (before, pick) => {
          const at = pick % before.length;
          const current = before[at] ?? null;
          const after = before.filter((id) => id !== current);
          const next = follow(after, before, current);
          if (after.length === 0) expect(next).toBeNull();
          else expect(next).toBe(after[Math.min(at, after.length - 1)]);
        },
      ),
    );
  });

  it('has none without a current lead', () => {
    expect(follow(['a'], ['a'], null)).toBeNull();
    expect(follow(['a'], ['b'], 'c')).toBeNull();
  });
});
