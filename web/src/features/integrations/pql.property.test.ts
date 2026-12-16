// docs/SPEC.md R-3.10.8 and R-5.1.19: the condition builder holds a rule's conditions as typed and gives
// them back unchanged; a condition it sends has exactly the fields of its kind; it sends none while a
// field is empty or no number. Properties over every condition the API's schema allows.
import fc from 'fast-check';

import {
  conditionOf,
  conditionsOf,
  draftOf,
  draftProblems,
  emptyDraft,
  KINDS,
  sameConditions,
  SIGNAL_TYPES,
  type ConditionDraft,
  type PqlCondition,
} from './pql';

const type = fc.oneof(fc.constantFrom(...SIGNAL_TYPES), fc.stringMatching(/^[a-z][a-z0-9_.]{0,63}$/));
const decimal = fc.stringMatching(/^-?(0|[1-9]\d{0,8})(\.\d{1,6})?$/);
const condition: fc.Arbitrary<PqlCondition> = fc.oneof(
  fc.record({ kind: fc.constant('event' as const), type }),
  fc.record({
    kind: fc.constant('property_at_least' as const),
    type,
    property: fc.stringMatching(/^[A-Za-z_][\w.-]{0,40}$/),
    value: decimal,
  }),
  fc.record({
    kind: fc.constant('count_at_least' as const),
    type,
    count: fc.integer({ min: 1, max: 1000 }),
    withinDays: fc.integer({ min: 1, max: 365 }),
  }),
);

const FIELDS = {
  event: ['kind', 'type'],
  property_at_least: ['kind', 'property', 'type', 'value'],
  count_at_least: ['count', 'kind', 'type', 'withinDays'],
} as const;

describe('a condition in the builder', () => {
  it('reads back as the rule’s condition', () => {
    fc.assert(
      fc.property(condition, (c) => {
        expect(conditionOf(draftOf(c))).toEqual(c);
        expect(draftProblems(draftOf(c))).toEqual({});
      }),
      { numRuns: 1000 },
    );
  });

  it('sends exactly the fields of its kind, whatever else was typed before the kind changed', () => {
    const typed = fc.string({ maxLength: 12 });
    fc.assert(
      fc.property(
        fc.constantFrom(...KINDS),
        type,
        fc.record({ property: typed, value: typed, count: typed, withinDays: typed }),
        (kind, t, rest) => {
          const draft: ConditionDraft = { ...rest, kind, type: t, custom: false };
          const c = conditionOf(draft);
          // Complete for its kind exactly when no field of its kind has a problem.
          expect(c === null).toBe(Object.keys(draftProblems(draft)).length > 0);
          if (c !== null) expect(Object.keys(c).sort()).toEqual([...FIELDS[kind]]);
        },
      ),
      { numRuns: 1000 },
    );
  });

  it('is incomplete while the type is empty or a number is not one', () => {
    expect(draftProblems({ ...emptyDraft(), type: '  ' })).toEqual({ type: 'required' });
    const count = { ...emptyDraft(), kind: 'count_at_least' as const };
    expect(draftProblems({ ...count, count: '3', withinDays: '' })).toEqual({ withinDays: 'required' });
    expect(draftProblems({ ...count, count: '1.5', withinDays: '-7' })).toEqual({
      count: 'whole',
      withinDays: 'whole',
    });
    const prop = { ...emptyDraft(), kind: 'property_at_least' as const, property: 'seats' };
    expect(draftProblems({ ...prop, value: '1e3' })).toEqual({ value: 'decimal' });
    expect(draftProblems({ ...prop, value: ' 12.5 ' })).toEqual({});
    expect(conditionOf({ ...prop, value: ' 12.5 ' })).toEqual({
      kind: 'property_at_least',
      type: 'signup',
      property: 'seats',
      value: '12.5',
    });
  });

  it('gives every condition or none', () => {
    fc.assert(
      fc.property(fc.array(condition, { minLength: 1, maxLength: 10 }), fc.nat(), (cs, at) => {
        const drafts = cs.map(draftOf);
        expect(conditionsOf(drafts)).toEqual(cs);
        const broken = drafts.map((d, i) => (i === at % drafts.length ? { ...d, type: '' } : d));
        expect(conditionsOf(broken)).toBeNull();
        expect(sameConditions(cs, cs)).toBe(true);
      }),
    );
  });

  // The API's PQLCondition schema (api/openapi.yaml): what the builder lets through, the server takes.
  const CONTRACT_VALUE = /^-?[0-9]+(\.[0-9]{1,18})?$/;
  const numberish = fc.oneof(
    fc.stringMatching(/^-?[0-9]{1,25}(\.[0-9]{1,25})?$/),
    fc.integer({ min: -5, max: 2000 }).map(String),
    fc.string({ maxLength: 8 }),
  );

  it('accepts only numbers within the limits the API takes', () => {
    fc.assert(
      fc.property(
        fc.constantFrom(...KINDS),
        numberish,
        numberish,
        numberish,
        (kind, value, count, withinDays) => {
          const draft: ConditionDraft = {
            ...emptyDraft(),
            kind,
            property: 'seats',
            value,
            count,
            withinDays,
          };
          const c = conditionOf(draft);
          if (c === null) return;
          if (c.value !== undefined) {
            expect(c.value).toMatch(CONTRACT_VALUE);
            expect(c.value.length).toBeLessThanOrEqual(40);
          }
          if (c.count !== undefined) {
            expect(c.count).toBeGreaterThanOrEqual(1);
            expect(c.count).toBeLessThanOrEqual(1000);
          }
          if (c.withinDays !== undefined) {
            expect(c.withinDays).toBeGreaterThanOrEqual(1);
            expect(c.withinDays).toBeLessThanOrEqual(365);
          }
        },
      ),
      { numRuns: 1000 },
    );
  });

  it('says which number is out of the API’s limits', () => {
    const count = { ...emptyDraft(), kind: 'count_at_least' as const };
    expect(draftProblems({ ...count, count: '0', withinDays: '400' })).toEqual({
      count: 'range',
      withinDays: 'range',
    });
    expect(draftProblems({ ...count, count: '1000', withinDays: '365' })).toEqual({});
    expect(draftProblems({ ...count, count: '1001', withinDays: '1' })).toEqual({ count: 'range' });
    const prop = { ...emptyDraft(), kind: 'property_at_least' as const, property: 'seats' };
    expect(draftProblems({ ...prop, value: '1.1234567890123456789' })).toEqual({ value: 'decimal' });
    expect(draftProblems({ ...prop, value: '1.123456789012345678' })).toEqual({});
    expect(draftProblems({ ...prop, value: '1'.repeat(41) })).toEqual({ value: 'decimal' });
  });
});
