// docs/SPEC.md R-3.3.4: a relationship's tags are edited as a comma-separated text. parseTags reads it
// back (trimmed, blanks dropped), and relationship.update sends tags only when their text was edited,
// so a stored tag holding a comma is never split by an edit of another field.
import fc from 'fast-check';

import { relationship } from './fixtures';
import { parseTags } from '../records/updates';
import { relationshipUpdateBody, tagsText } from './Relationships';

/** A tag as the editor writes it: 1–50 characters, no comma, no surrounding space. */
const tag = fc
  .string({ minLength: 1, maxLength: 50 })
  .map((s) => s.replaceAll(',', '').trim())
  .filter((s) => s !== '');

describe('parseTags (R-3.3.4)', () => {
  it('reads back the tags it was given, for tags without commas', () => {
    fc.assert(
      fc.property(fc.array(tag, { maxLength: 20 }), (tags) => {
        expect(parseTags(tagsText(tags))).toEqual(tags);
      }),
    );
  });

  it('never answers a blank or untrimmed tag, nor one holding a comma', () => {
    fc.assert(
      fc.property(fc.string({ maxLength: 200 }), (text) => {
        for (const t of parseTags(text)) {
          expect(t).not.toBe('');
          expect(t).toBe(t.trim());
          expect(t).not.toContain(',');
        }
      }),
    );
  });
});

describe('relationshipUpdateBody tags (R-3.3.4)', () => {
  it('leaves any stored tags alone when only the status changed, commas and all', () => {
    fc.assert(
      fc.property(fc.array(fc.string({ minLength: 1, maxLength: 50 }), { maxLength: 10 }), (tags) => {
        const r = relationship({ tags });
        const body = relationshipUpdateBody(r, {
          line: r.businessLineId,
          status: 'former',
          basis: r.contactBasis,
          ownerId: r.ownerId ?? null,
          tags: tagsText(r.tags),
          custom: {},
        });
        expect(body).not.toHaveProperty('tags');
      }),
    );
  });

  it('does not split a tag holding a comma on a status-only edit (regression)', () => {
    const r = relationship({ tags: ['Acme, Inc.'] });
    expect(
      relationshipUpdateBody(r, {
        line: r.businessLineId,
        status: 'partner',
        basis: r.contactBasis,
        ownerId: r.ownerId ?? null,
        tags: tagsText(r.tags),
        custom: {},
      }),
    ).toEqual({ relationshipId: r.id, status: 'partner' });
  });
});
