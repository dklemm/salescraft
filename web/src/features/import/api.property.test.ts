// docs/SPEC.md R-3.9.8, R-3.9.9 and R-5.1.20: the file goes up as its bytes in base64, whatever its size;
// the wizard offers only the targets an import of its kind and line takes (R-3.9.9's CheckMapping), the
// custom fields that apply to its records and take a cell's value; it starts from the server's
// suggestion, keeping only what it offers.
import fc from 'fast-check';

import type { Schemas } from '../../api/client';
import {
  entityOf,
  FIELD_TARGETS,
  KINDS,
  previewQuery,
  samples,
  startingMapping,
  takes,
  targetsFor,
  toBase64,
} from './api';

const LINE = '01900000-0000-7000-8000-00000000000a';
const OTHER = '01900000-0000-7000-8000-00000000000b';

describe('the file’s content', () => {
  it('is its bytes in base64, also past one chunk', () => {
    fc.assert(
      fc.property(fc.uint8Array({ maxLength: 70_000 }), (bytes) => {
        expect(toBase64(bytes)).toBe(Buffer.from(bytes).toString('base64'));
      }),
      { numRuns: 60 },
    );
  });
});

const field = fc.record({
  id: fc.uuid(),
  key: fc.stringMatching(/^[a-z][a-z0-9_]{0,20}$/),
  label: fc.string({ minLength: 1, maxLength: 20 }),
  entityType: fc.constantFrom('person', 'organisation', 'lead', 'deal', 'relationship'),
  type: fc.constantFrom(
    'text',
    'long_text',
    'number',
    'money',
    'date',
    'boolean',
    'single_select',
    'multi_select',
    'url',
    'person_ref',
    'org_ref',
  ),
  businessLineId: fc.option(fc.constantFrom(LINE, OTHER), { nil: undefined }),
  required: fc.boolean(),
}) as fc.Arbitrary<Schemas['CustomField']>;

describe('the targets offered', () => {
  it('are only those the kind and line take, each once', () => {
    fc.assert(
      fc.property(
        fc.constantFrom(...KINDS),
        fc.option(fc.constant(LINE), { nil: undefined }),
        fc.array(field, { maxLength: 12 }),
        (kind, line, fields) => {
          const offered = targetsFor(kind, line, fields);
          for (const o of offered) {
            expect(takes(kind, o.entity, line !== undefined)).toBe(true);
            expect(entityOf(o.target)).toBe(o.entity);
            if ('field' in o) {
              expect(['money', 'person_ref', 'org_ref']).not.toContain(o.field.type);
              expect([undefined, line]).toContain(o.field.businessLineId);
              expect(o.target).toBe(`${o.entity}.custom.${o.field.key}`);
            }
          }
          // Every plain field the kind and line take is offered.
          const plain = FIELD_TARGETS.filter((t) => takes(kind, entityOf(t) ?? 'person', line !== undefined));
          expect(offered.filter((o) => !('field' in o)).map((o) => o.target)).toEqual(plain);
        },
      ),
    );
  });

  it('follow R-3.9.9: no person in an organisations import, leads only in leads imports, relationships with a line', () => {
    const plain = (kind: (typeof KINDS)[number], line?: string) =>
      targetsFor(kind, line, []).map((o) => o.target);
    expect(plain('organisations', LINE)).toEqual([
      'organisation.name',
      'organisation.domain',
      'organisation.country',
      'relationship.status',
      'relationship.tags',
      'relationship.contact_basis',
    ]);
    expect(plain('people')).not.toContain('lead.title');
    expect(plain('people').some((t) => t.startsWith('relationship.'))).toBe(false);
    expect(plain('leads', LINE)).toContain('lead.score');
  });
});

describe('the starting mapping', () => {
  it('has a target per column, each one offered or none', () => {
    fc.assert(
      fc.property(
        fc.constantFrom(...KINDS),
        fc.array(fc.string({ maxLength: 8 }), { minLength: 1, maxLength: 20 }),
        fc.array(fc.oneof(fc.constantFrom(...FIELD_TARGETS), fc.constant(''), fc.string()), {
          maxLength: 25,
        }),
        (kind, header, suggested) => {
          const offered = targetsFor(kind, undefined, []);
          const mapping = startingMapping({ header, suggestedMapping: suggested }, offered);
          expect(mapping).toHaveLength(header.length);
          for (const [i, t] of mapping.entries()) {
            if (t !== '') {
              expect(offered.map((o) => o.target)).toContain(t);
              expect(t).toBe(suggested[i]);
            }
          }
        },
      ),
    );
  });
});

describe('the dry run’s query and the samples', () => {
  it('sends the mapping as a JSON array and only the choices made', () => {
    expect(previewQuery(['person.email', ''], { duplicates: 'skip' })).toEqual({
      mapping: '["person.email",""]',
      duplicates: 'skip',
    });
    expect(
      previewQuery([], { duplicates: 'fill_empty', contactBasis: 'cold', relationshipStatus: 'prospect' }),
    ).toEqual({
      mapping: '[]',
      duplicates: 'fill_empty',
      contactBasis: 'cold',
      relationshipStatus: 'prospect',
    });
  });

  it('shows up to three non-empty cells of a column, in the file’s order', () => {
    const sample = [
      ['a@x.com', ''],
      ['  ', 'Acme'],
      ['b@x.com'],
      ['c@x.com', 'Globex'],
      ['d@x.com', 'Initech'],
    ];
    expect(samples(sample, 0)).toEqual(['a@x.com', 'b@x.com', 'c@x.com']);
    expect(samples(sample, 1)).toEqual(['Acme', 'Globex', 'Initech']);
    expect(samples(sample, 2)).toEqual([]);
  });
});
