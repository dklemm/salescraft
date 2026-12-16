// missingRequired (R-5.1.10, inbound/14): exactly the required fields in use whose value is none
// (absent, null, blank text, an empty list), in the fields' order.
import fc from 'fast-check';

import type { CustomField } from '../records/CustomFieldInput';
import { missingRequired, stillMissing, withMissingNo } from './missing';

// The values that are no value (R-3.8.6: absent, null, blank text, an empty list) and some that are,
// kept apart so the expected result comes from the generator, never from the code under test.
const empty = fc.constantFrom<unknown>(undefined, null, '', '  ', []);
const filled = fc.oneof(
  fc.constantFrom<unknown>('x', 'Retail', ['a'], ['a', 'b'], false, true, 0),
  fc.integer(),
);

const fieldsAndValues = fc
  .uniqueArray(
    fc.record({
      key: fc.stringMatching(/^[a-z]{1,8}$/),
      type: fc.constantFrom('text' as const, 'boolean' as const, 'multi_select' as const),
      required: fc.boolean(),
      archived: fc.boolean(),
      blank: fc.boolean(),
    }),
    { selector: (f) => f.key, maxLength: 8 },
  )
  .chain((specs) =>
    fc.tuple(...specs.map((f) => (f.blank ? empty : filled))).map((vals) => ({ specs, vals })),
  )
  .map(({ specs, vals }) => ({
    specs,
    fields: specs.map((f, i): CustomField => ({
      id: `cf-${f.key}`,
      entityType: 'person',
      key: f.key,
      label: f.key.toUpperCase(),
      type: f.type,
      options: [],
      position: i,
      required: f.required,
      version: 1,
      createdAt: '2026-12-01T10:00:00Z',
      ...(f.archived && { archivedAt: '2026-12-02T10:00:00Z' }),
    })),
    values: Object.fromEntries(
      specs.flatMap((f, i) => (vals[i] === undefined ? [] : [[f.key, vals[i]] as const])),
    ),
  }));

const keys = (fields: readonly CustomField[]) => fields.map((f) => f.key);

describe('missingRequired', () => {
  it('is the required fields in use generated without a value, in order', () => {
    fc.assert(
      fc.property(fieldsAndValues, ({ specs, fields, values }) => {
        const want = specs.filter((f) => f.required && !f.archived && f.blank).map((f) => f.key);
        expect(keys(missingRequired(fields, values))).toEqual(want);
      }),
    );
  });

  it('finds none once every field holds a value', () => {
    fc.assert(
      fc.property(fieldsAndValues, ({ fields }) => {
        const all = Object.fromEntries(fields.map((f) => [f.key, 'x']));
        expect(missingRequired(fields, all)).toEqual([]);
      }),
    );
  });
});

describe('the editor of a record missing fields (inbound#a152)', () => {
  it('still asks for every missing field left empty but a yes/no one', () => {
    fc.assert(
      fc.property(fieldsAndValues, ({ specs, fields, values }) => {
        const want = specs
          .filter((f) => f.required && !f.archived && f.blank && f.type !== 'boolean')
          .map((f) => f.key);
        expect(keys(stillMissing(fields, values))).toEqual(want);
      }),
    );
  });

  it('saves an untouched missing yes/no field as no and leaves every other value as it was', () => {
    fc.assert(
      fc.property(fieldsAndValues, ({ specs, fields, values }) => {
        const got = withMissingNo(fields, values);
        for (const f of specs) {
          if (f.required && !f.archived && f.blank && f.type === 'boolean') expect(got[f.key]).toBe(false);
          else expect(got[f.key]).toEqual(values[f.key]);
        }
      }),
    );
  });
});

describe('missingRequired by example', () => {
  it('leaves out optional and archived fields, and those with a value', () => {
    const base = {
      entityType: 'person' as const,
      type: 'text' as const,
      options: [],
      position: 0,
      version: 1,
      createdAt: '2026-12-01T10:00:00Z',
    };
    const fields: CustomField[] = [
      { ...base, id: '1', key: 'industry', label: 'Industry', required: true },
      { ...base, id: '2', key: 'tier', label: 'Tier', required: false },
      {
        ...base,
        id: '3',
        key: 'legacy',
        label: 'Legacy',
        required: true,
        archivedAt: '2026-12-02T10:00:00Z',
      },
      { ...base, id: '4', key: 'region', label: 'Region', required: true },
    ];
    expect(missingRequired(fields, { region: 'EMEA' }).map((f) => f.key)).toEqual(['industry']);
    expect(missingRequired(fields, { industry: ' ', region: [] }).map((f) => f.key)).toEqual([
      'industry',
      'region',
    ]);
  });
});
