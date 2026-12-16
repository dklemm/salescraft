import fc from 'fast-check';

import { KINDS } from './api';
import { IMPORT_PATH, importStartPath } from './links';

describe('importStartPath', () => {
  it('names the kind, and the line when one is given', () => {
    expect(importStartPath('people')).toBe('/import?kind=people');
    expect(importStartPath('leads', 'line-1')).toBe('/import?kind=leads&line=line-1');
  });

  it('gives back the kind and the line the wizard reads, whatever the line id holds', () => {
    fc.assert(
      fc.property(
        fc.constantFrom(...KINDS),
        fc.option(fc.string({ minLength: 1 }), { nil: undefined }),
        (kind, line) => {
          const url = new URL(importStartPath(kind, line), 'https://crm.example');
          expect(url.pathname).toBe(IMPORT_PATH);
          expect(url.searchParams.get('kind')).toBe(kind);
          expect(url.searchParams.get('line')).toBe(line ?? null);
        },
      ),
    );
  });
});
