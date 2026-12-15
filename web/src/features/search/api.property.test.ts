// docs/SPEC.md R-3.3.9: the search term the palette sends is one the server takes (1–100 characters,
// no control characters, not blank) or none at all, and keeps what was typed otherwise.
import fc from 'fast-check';

import { searchTerm, TERM_MAX } from './api';

const CONTROL = /[\u0000-\u001f\u007f-\u009f]/u; // eslint-disable-line no-control-regex -- what the server refuses

describe('searchTerm', () => {
  it('is empty or a term the server takes', () => {
    fc.assert(
      fc.property(fc.string({ unit: 'binary', maxLength: 300 }), (typed) => {
        const term = searchTerm(typed);
        if (term === '') return;
        expect(Array.from(term).length).toBeLessThanOrEqual(TERM_MAX);
        expect(term).not.toMatch(CONTROL);
        expect(term).toBe(term.trim());
      }),
    );
  });

  it('keeps a plain term as typed, without the spaces around it', () => {
    fc.assert(
      fc.property(fc.stringMatching(/^[a-zA-Z0-9@.+ äöüé-]{1,100}$/), (typed) => {
        expect(searchTerm(typed)).toBe(typed.trim());
      }),
    );
  });

  it('is the same when applied twice', () => {
    fc.assert(
      fc.property(fc.string({ unit: 'binary', maxLength: 300 }), (typed) => {
        expect(searchTerm(searchTerm(typed))).toBe(searchTerm(typed));
      }),
    );
  });

  it('turns control characters into spaces and cuts at 100 characters', () => {
    expect(searchTerm('anna\u0000berg')).toBe('anna berg');
    expect(searchTerm('\t\n')).toBe('');
    expect(Array.from(searchTerm('😀'.repeat(150)))).toHaveLength(TERM_MAX);
  });
});
