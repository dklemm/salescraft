// Settings › Integrations' PQL rules (docs/SPEC.md R-3.10.8 to R-3.10.10, R-5.1.19): a product's rules
// and the preview of what a rule would match, as TanStack Query hooks over the generated client, and the
// pure pieces of the condition builder: a condition as the form holds it (every field as typed) and back.
// The server checks every rule; the form only says which field is empty or no number before sending.
import { useQuery, type QueryKey } from '@tanstack/react-query';

import { call, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';
import { leadKeys } from '../leads/api';

export type PqlRule = Schemas['PQLRule'];
export type PqlCondition = Schemas['PQLCondition'];
export type ConditionKind = PqlCondition['kind'];
export type PqlPreview = Schemas['PQLPreview'];

export const KINDS: readonly ConditionKind[] = ['event', 'property_at_least', 'count_at_least'];

/** The signal types every product sends (R-3.10.4); any other matching the pattern is the product's own. */
export const SIGNAL_TYPES = [
  'signup',
  'activated',
  'usage',
  'trial_started',
  'trial_ending',
  'subscribed',
  'cancelled',
] as const;
export type SignalType = (typeof SIGNAL_TYPES)[number];

export function isSignalType(type: string): type is SignalType {
  return (SIGNAL_TYPES as readonly string[]).includes(type);
}

/** The most conditions a rule has, and the most characters of its name (R-3.10.8). */
export const MAX_CONDITIONS = 10;
export const RULE_NAME_MAX = 100;

export const pqlKeys = {
  root: ['pql-rules'] as const,
  of: (productId: string): QueryKey => ['pql-rules', productId],
  preview: (productId: string, conditions: string): QueryKey => [
    'pql-rules',
    productId,
    'preview',
    conditions,
  ],
};

/** What a rule command changes: the rules, and the leads it evaluates again (their PQL flags). */
export const ruleChanges: readonly QueryKey[] = [pqlKeys.root, leadKeys.root];

/** A product's rules in use, oldest first (R-3.10.10); none asked for without a product. */
export function usePqlRules(productId: string | undefined) {
  const api = useApi();
  return useQuery({
    queryKey: pqlKeys.of(productId ?? ''),
    enabled: productId !== undefined,
    queryFn: async () =>
      (await call(api.GET('/v1/products/{id}/pql-rules', { params: { path: { id: productId ?? '' } } })))
        .pqlRules,
  });
}

/**
 * How many of the product's new and qualified leads a rule of the conditions would match now
 * (R-3.10.10); `conditions` is their JSON (conditionsJson), asked only once every condition is complete
 * and only while `enabled` (the rule's dialog is open). Its answer stays while the next is read.
 */
export function usePqlPreview(productId: string, conditions: string | null, enabled: boolean) {
  const api = useApi();
  const json = conditions ?? '';
  return useQuery({
    queryKey: pqlKeys.preview(productId, json),
    enabled: enabled && conditions !== null && conditions !== '[]',
    placeholderData: (previous) => previous,
    queryFn: () =>
      call(
        api.GET('/v1/products/{id}/pql-rules/preview', {
          params: { path: { id: productId }, query: { conditions: json } },
        }),
      ),
  });
}

/**
 * The conditions as the preview takes them, or null while one is incomplete. A string, so that a value
 * kept while the builder rests (useDebounced) is the same from render to render.
 */
export function conditionsJson(conditions: readonly PqlCondition[] | null): string | null {
  return conditions === null ? null : JSON.stringify(conditions);
}

/** A condition as the form holds it: its kind, and every field as typed. */
export interface ConditionDraft {
  kind: ConditionKind;
  /** One of SIGNAL_TYPES, or (custom) the product's own type as typed. */
  type: string;
  /** The type is the product's own, typed, rather than one of SIGNAL_TYPES. */
  custom: boolean;
  property: string;
  value: string;
  count: string;
  withinDays: string;
}

/** A new condition: "signed up". */
export function emptyDraft(): ConditionDraft {
  return { kind: 'event', type: 'signup', custom: false, property: '', value: '', count: '', withinDays: '' };
}

/** A rule's condition as the form shows it. */
export function draftOf(c: PqlCondition): ConditionDraft {
  return {
    kind: c.kind,
    type: c.type,
    custom: !isSignalType(c.type),
    property: c.property ?? '',
    value: c.value ?? '',
    count: c.count === undefined ? '' : String(c.count),
    withinDays: c.withinDays === undefined ? '' : String(c.withinDays),
  };
}

export type DraftField = 'type' | 'property' | 'value' | 'count' | 'withinDays';
/**
 * What is wrong with a field as typed: empty, not the number it must be, or (range) a whole number
 * outside the field's RANGES.
 */
export type DraftProblem = 'required' | 'whole' | 'decimal' | 'range';

/**
 * The least and most of each whole-number field, as the API's PQLCondition schema has them
 * (api/openapi.yaml), so the form says which field is wrong before the server refuses it (R-5.1.19).
 */
export const RANGES = {
  count: { min: 1, max: 1000 },
  withinDays: { min: 1, max: 365 },
} as const;

/** The most characters of a property's least value, and its fractional digits (api/openapi.yaml). */
export const VALUE_MAX = 40;
const WHOLE = /^\d{1,9}$/;
/** A decimal as R-3.10.8 takes it, written plainly: "3", "-1", "12.5"; the API's own pattern. */
const DECIMAL = /^-?[0-9]+(\.[0-9]{1,18})?$/;

/** The fields of the draft's kind that are empty or not a number (none: it is complete). */
export function draftProblems(d: ConditionDraft): Partial<Record<DraftField, DraftProblem>> {
  const problems: Partial<Record<DraftField, DraftProblem>> = {};
  if (d.type.trim() === '') problems.type = 'required';
  if (d.kind === 'property_at_least') {
    if (d.property.trim() === '') problems.property = 'required';
    const value = d.value.trim();
    if (value === '') problems.value = 'required';
    else if (value.length > VALUE_MAX || !DECIMAL.test(value)) problems.value = 'decimal';
  }
  if (d.kind === 'count_at_least') {
    for (const field of ['count', 'withinDays'] as const) {
      const text = d[field].trim();
      if (text === '') problems[field] = 'required';
      else if (!WHOLE.test(text)) problems[field] = 'whole';
      else if (Number(text) < RANGES[field].min || Number(text) > RANGES[field].max)
        problems[field] = 'range';
    }
  }
  return problems;
}

/** The condition the draft says, with exactly the fields of its kind; null while a field is missing. */
export function conditionOf(d: ConditionDraft): PqlCondition | null {
  if (Object.keys(draftProblems(d)).length > 0) return null;
  const type = d.type.trim();
  switch (d.kind) {
    case 'event':
      return { kind: 'event', type };
    case 'property_at_least':
      return { kind: 'property_at_least', type, property: d.property.trim(), value: d.value.trim() };
    case 'count_at_least':
      return {
        kind: 'count_at_least',
        type,
        count: Number(d.count.trim()),
        withinDays: Number(d.withinDays.trim()),
      };
  }
}

/** Every condition of the drafts, or null while one is incomplete. */
export function conditionsOf(drafts: readonly ConditionDraft[]): PqlCondition[] | null {
  const out: PqlCondition[] = [];
  for (const d of drafts) {
    const c = conditionOf(d);
    if (c === null) return null;
    out.push(c);
  }
  return out;
}

/** Whether two lists of conditions say the same (a rule's update sends its conditions only if not). */
export function sameConditions(a: readonly PqlCondition[], b: readonly PqlCondition[]): boolean {
  const norm = (cs: readonly PqlCondition[]) => JSON.stringify(cs.map((c) => conditionOf(draftOf(c)) ?? c));
  return norm(a) === norm(b);
}
