// The workspace's catalogue as TanStack Query hooks: business lines, pipelines and stages, products,
// custom fields, activity types, lost reasons and the currencies (docs/SPEC.md §3.2, §3.7, §3.8). Every
// write is one command (POST /v1/commands/<name>), sent with the version the screen read as If-Match
// where the command changes a versioned record; the answers it may have changed are read again after.
import { useMutation, useQuery, useQueryClient, type QueryKey } from '@tanstack/react-query';

import { call, sendCommand, type CommandCall, type CommandPath, type Schemas } from './client';
import { useApi } from './context';
import { keys } from './queries';

export const catalogueKeys = {
  currencies: ['currencies'] as const,
  pipelines: ['pipelines'] as const,
  products: ['products'] as const,
  lostReasons: ['lost-reasons'] as const,
  activityTypes: ['activity-types'] as const,
  customFields: ['custom-fields'] as const,
  people: ['people'] as const,
  organisations: ['organisations'] as const,
  /** Every deals answer (lists, a contact's deals): what a deal, contact or activity command may change. */
  deals: ['deals'] as const,
};

export type EntityType = Schemas['CustomField']['entityType'];
export type FieldType = Schemas['CustomField']['type'];
export type MotionType = Schemas['Pipeline']['motionType'];
export type LineColour = Schemas['BusinessLine']['colour'];

/** The ISO 4217 currencies with their exponents (the server's list, never re-typed here; E2). */
export function useCurrencies() {
  const api = useApi();
  return useQuery({
    queryKey: catalogueKeys.currencies,
    queryFn: async () => (await call(api.GET('/v1/currencies'))).currencies,
    staleTime: Infinity,
  });
}

/** The pipelines of the lines the reader may see (or of one line), each with its stages in order. */
export function usePipelines(businessLine?: string) {
  const api = useApi();
  return useQuery({
    queryKey: [...catalogueKeys.pipelines, businessLine ?? 'all'],
    queryFn: async () =>
      (
        await call(
          api.GET('/v1/pipelines', {
            params: { query: businessLine === undefined ? {} : { businessLine } },
          }),
        )
      ).pipelines,
  });
}

export function useProducts() {
  const api = useApi();
  return useQuery({
    queryKey: catalogueKeys.products,
    queryFn: async () => (await call(api.GET('/v1/products'))).products,
  });
}

export function useLostReasons() {
  const api = useApi();
  return useQuery({
    queryKey: catalogueKeys.lostReasons,
    queryFn: async () => (await call(api.GET('/v1/lost-reasons'))).lostReasons,
  });
}

/**
 * Every pipeline, product and lost reason, archived ones too: a record's history names what it was
 * given then, archived since or not (R-3.7.9). Under each one's key, so whatever changes those reads
 * these again.
 */
export function useAllPipelines() {
  const api = useApi();
  return useQuery({
    queryKey: [...catalogueKeys.pipelines, 'with-archived'],
    queryFn: async () =>
      (await call(api.GET('/v1/pipelines', { params: { query: { archived: true } } }))).pipelines,
  });
}

export function useAllProducts() {
  const api = useApi();
  return useQuery({
    queryKey: [...catalogueKeys.products, 'with-archived'],
    queryFn: async () =>
      (await call(api.GET('/v1/products', { params: { query: { archived: true } } }))).products,
  });
}

export function useAllLostReasons() {
  const api = useApi();
  return useQuery({
    queryKey: [...catalogueKeys.lostReasons, 'with-archived'],
    queryFn: async () =>
      (await call(api.GET('/v1/lost-reasons', { params: { query: { archived: true } } }))).lostReasons,
  });
}

export function useActivityTypes() {
  const api = useApi();
  return useQuery({
    queryKey: catalogueKeys.activityTypes,
    queryFn: async () => (await call(api.GET('/v1/activity-types'))).activityTypes,
  });
}

/**
 * Every activity type, archived ones too: their keys stay taken (R-3.7.1), so a new type's suggested
 * key avoids them. Under the activity types' key, so whatever changes those reads this again.
 */
export function useAllActivityTypes() {
  const api = useApi();
  return useQuery({
    queryKey: [...catalogueKeys.activityTypes, 'with-archived'],
    queryFn: async () =>
      (await call(api.GET('/v1/activity-types', { params: { query: { archived: true } } }))).activityTypes,
  });
}

/**
 * Every custom field, archived ones too: their keys stay taken (R-3.8.2), so a new field's suggested
 * key avoids them. Under the custom fields' key, so whatever changes those reads this again.
 */
export function useAllCustomFields() {
  const api = useApi();
  return useQuery({
    queryKey: [...catalogueKeys.customFields, 'with-archived'],
    queryFn: async () =>
      (await call(api.GET('/v1/custom-fields', { params: { query: { archived: true } } }))).customFields,
  });
}

/** The custom fields in use, of one entity type or all; with a line, those a record of it has. */
export function useCustomFields(entityType?: EntityType, businessLine?: string) {
  const api = useApi();
  return useQuery({
    queryKey: [...catalogueKeys.customFields, entityType ?? 'all', businessLine ?? 'all'],
    queryFn: async () =>
      (
        await call(
          api.GET('/v1/custom-fields', {
            params: {
              query: {
                ...(entityType !== undefined && { entityType }),
                ...(businessLine !== undefined && { businessLine }),
              },
            },
          }),
        )
      ).customFields,
  });
}

/** A person's or an organisation's name, for a picker or a reference shown by id. */
export function useRecordName(kind: 'person' | 'organisation', id: string | null) {
  const api = useApi();
  return useQuery({
    queryKey: [...(kind === 'person' ? catalogueKeys.people : catalogueKeys.organisations), 'name', id],
    enabled: id !== null,
    queryFn: async () => {
      const path = { path: { id: id ?? '' } };
      return kind === 'person'
        ? (await call(api.GET('/v1/people/{id}', { params: path }))).name
        : (await call(api.GET('/v1/organisations/{id}', { params: path }))).name;
    },
    staleTime: 60_000,
  });
}

/** People or organisations whose name, email or domain matches a search term, at most `limit`. */
export function useRecordSearch(kind: 'person' | 'organisation', q: string, limit = 8) {
  const api = useApi();
  // Keyed by what is sent: the trimmed term and the limit.
  const term = q.trim();
  return useQuery({
    queryKey: [
      ...(kind === 'person' ? catalogueKeys.people : catalogueKeys.organisations),
      'search',
      term,
      limit,
    ],
    enabled: term !== '',
    queryFn: async () => {
      const query = { params: { query: { q: term, limit } } };
      return kind === 'person'
        ? (await call(api.GET('/v1/people', query))).people
        : (await call(api.GET('/v1/organisations', query))).organisations;
    },
  });
}

/**
 * A command as a mutation: sends it, then reads again the answers it may have changed (whether it
 * succeeded or not: a refusal such as a version conflict means the screen's copy is stale).
 */
export function useCommand<P extends CommandPath>(path: P, changes: readonly QueryKey[]) {
  const api = useApi();
  const client = useQueryClient();
  return useMutation({
    mutationFn: (input: CommandCall<P>) => sendCommand(api, path, input),
    onSettled: () => Promise.all(changes.map((queryKey) => client.invalidateQueries({ queryKey }))),
  });
}

/** What changes with a business line: the lines, and the pipelines and lost reasons a template adds. */
export const lineChanges: readonly QueryKey[] = [
  keys.businessLines,
  catalogueKeys.pipelines,
  catalogueKeys.lostReasons,
];
