// The CSV import's reads and writes (docs/SPEC.md R-3.9.7 to R-3.9.11, R-5.1.20) as TanStack Query hooks
// over the generated client, and the pure pieces of the wizard: the file as the upload sends it
// (base64), the columns' targets an import of a kind takes, and the dry run's query. The server reads
// the file, suggests the mapping, plans every row and refuses what it does not take; the wizard only
// offers what it may send.
import { keepPreviousData, useQuery, type QueryKey } from '@tanstack/react-query';

import { catalogueKeys } from '../../api/catalogue';
import { call, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';
import { leadKeys } from '../leads/api';

export type Import = Schemas['Import'];
export type ImportDetail = Schemas['ImportDetail'];
export type ImportKind = Import['kind'];
export type ImportPreview = Schemas['ImportPreview'];
export type ImportCounts = Schemas['ImportCounts'];
export type RowErrorCode = Schemas['ImportRowError']['code'];
export type ContactBasis = NonNullable<Schemas['RunImportInput']['contactBasis']>;
export type Duplicates = NonNullable<Schemas['RunImportInput']['duplicates']>;
export type RelationshipStatus = NonNullable<Schemas['RunImportInput']['relationshipStatus']>;
type CustomField = Schemas['CustomField'];

export const KINDS: readonly ImportKind[] = ['people', 'organisations', 'leads'];

/** The contact bases an import offers, the default first (docs/assumptions/inbound.md#a11). */
export const BASES: readonly ContactBasis[] = ['cold', 'inbound', 'consent', 'existing_customer', 'referral'];

/** What a matched record gets, the default first (docs/assumptions/inbound.md#a12). */
export const DUPLICATES: readonly Duplicates[] = ['fill_empty', 'skip', 'overwrite'];

/** The statuses of the relationships an import opens, the default first (R-3.9.10). */
export const RELATIONSHIP_STATUSES: readonly RelationshipStatus[] = [
  'prospect',
  'active',
  'customer',
  'former',
  'partner',
  'do_not_contact',
];

/** The largest file the upload takes (R-3.9.7: 5 MiB); a larger one is refused before it is sent. */
export const MAX_FILE_BYTES = 5 * 1024 * 1024;

export const importKeys = {
  root: ['imports'] as const,
  detail: (id: string): QueryKey => ['imports', id],
  /** Outside root, so that what changes the imports does not read a finished import's dry run again. */
  preview: (id: string, query: PreviewQuery): QueryKey => ['import-previews', id, query],
};

/**
 * What an import's run changes: the import, and the people, organisations and leads it wrote. Not its
 * dry runs, which are keyed outside importKeys.root: once it ran, the server refuses them (409
 * import_done), so reading them again would only show a refusal after a run that succeeded.
 */
export const runChanges: readonly QueryKey[] = [
  importKeys.root,
  leadKeys.root,
  catalogueKeys.people,
  catalogueKeys.organisations,
];

/** What uploading or discarding changes: the imports. */
export const importChanges: readonly QueryKey[] = [importKeys.root];

/** An import with its header, its first rows while it has its file, and the mapping suggested now. */
export function useImport(id: string) {
  const api = useApi();
  return useQuery({
    queryKey: importKeys.detail(id),
    queryFn: () => call(api.GET('/v1/imports/{id}', { params: { path: { id } } })),
  });
}

/** The import's choices besides the mapping, as import.run and the dry run take them. */
export interface RunOptions {
  duplicates: Duplicates;
  /** Only with a line: the relationships' basis and status. */
  contactBasis?: ContactBasis;
  relationshipStatus?: RelationshipStatus;
}

export interface PreviewQuery {
  mapping: string;
  duplicates: Duplicates;
  contactBasis?: ContactBasis;
  relationshipStatus?: RelationshipStatus;
}

/** The dry run's query parameters: the mapping as a JSON array, and the choices that have a value. */
export function previewQuery(mapping: readonly string[], options: RunOptions): PreviewQuery {
  return {
    mapping: JSON.stringify(mapping),
    duplicates: options.duplicates,
    ...(options.contactBasis !== undefined && { contactBasis: options.contactBasis }),
    ...(options.relationshipStatus !== undefined && { relationshipStatus: options.relationshipStatus }),
  };
}

/** The dry run (R-3.9.11): what the run would do now, with the counts and the first 200 rows' plans. */
export function usePreview(id: string, mapping: readonly string[], options: RunOptions) {
  const api = useApi();
  const query = previewQuery(mapping, options);
  return useQuery({
    queryKey: importKeys.preview(id, query),
    placeholderData: keepPreviousData,
    queryFn: () => call(api.GET('/v1/imports/{id}/preview', { params: { path: { id }, query } })),
  });
}

/**
 * The file's bytes in base64, as import.upload takes its content: in chunks, so a file of 5 MiB does
 * not pass more arguments to String.fromCharCode than the engine allows.
 */
export function toBase64(bytes: Uint8Array): string {
  const CHUNK = 0x8000;
  let binary = '';
  for (let i = 0; i < bytes.length; i += CHUNK) {
    binary += String.fromCharCode(...bytes.subarray(i, i + CHUNK));
  }
  return btoa(binary);
}

/** The fields a column maps to besides custom fields, in the API's order (R-3.9.9). */
export const FIELD_TARGETS = [
  'person.email',
  'person.name',
  'person.first_name',
  'person.last_name',
  'person.phone',
  'person.title',
  'person.country',
  'organisation.name',
  'organisation.domain',
  'organisation.country',
  'lead.title',
  'lead.score',
  'relationship.status',
  'relationship.tags',
  'relationship.contact_basis',
] as const;
export type FieldTarget = (typeof FIELD_TARGETS)[number];

/** The record a target writes to. */
export type TargetEntity = 'person' | 'organisation' | 'lead' | 'relationship';

export function entityOf(target: string): TargetEntity | undefined {
  const entity = target.split('.')[0];
  return entity === 'person' || entity === 'organisation' || entity === 'lead' || entity === 'relationship'
    ? entity
    : undefined;
}

/** Whether an import of the kind, with a line or without, takes the entity's targets (R-3.9.9). */
export function takes(kind: ImportKind, entity: TargetEntity, hasLine: boolean): boolean {
  switch (entity) {
    case 'person':
      return kind !== 'organisations';
    case 'lead':
      return kind === 'leads';
    case 'relationship':
      return hasLine;
    case 'organisation':
      return true;
  }
}

/** A column's target the wizard offers: a field, or a custom field with its label. */
export type TargetOption =
  | { target: FieldTarget; entity: TargetEntity }
  | { target: string; entity: TargetEntity; field: CustomField };

/** Whether a custom field takes values from a cell: money and record references do not (#a112). */
export function importable(field: Pick<CustomField, 'type'>): boolean {
  return field.type !== 'money' && field.type !== 'person_ref' && field.type !== 'org_ref';
}

/**
 * The targets an import of the kind offers, in the API's order, then the custom fields of the people,
 * organisations and leads it writes that apply to a record of its line (the workspace's and the line's
 * own) and take values from a cell.
 */
export function targetsFor(
  kind: ImportKind,
  line: string | undefined,
  fields: readonly CustomField[],
): TargetOption[] {
  const hasLine = line !== undefined;
  const plain: TargetOption[] = FIELD_TARGETS.flatMap((target) => {
    const entity = entityOf(target);
    return entity !== undefined && takes(kind, entity, hasLine) ? [{ target, entity }] : [];
  });
  const custom: TargetOption[] = fields.flatMap((field) => {
    const entity = field.entityType;
    if (entity !== 'person' && entity !== 'organisation' && entity !== 'lead') return [];
    const applies = field.businessLineId === undefined || field.businessLineId === line;
    if (!applies || field.archivedAt !== undefined || !importable(field) || !takes(kind, entity, hasLine))
      return [];
    return [{ target: `${entity}.custom.${field.key}`, entity, field }];
  });
  return [...plain, ...custom];
}

/**
 * The mapping the wizard starts from: the server's suggestion, each target kept only where the wizard
 * offers it (so a stale suggestion never sends one it cannot show), one column per header cell.
 */
export function startingMapping(
  detail: Pick<ImportDetail, 'header' | 'suggestedMapping'>,
  offered: readonly TargetOption[],
): string[] {
  const known = new Set(offered.map((o) => o.target));
  return detail.header.map((_, i) => {
    const t = detail.suggestedMapping[i] ?? '';
    return known.has(t) ? t : '';
  });
}

/** Up to `n` of the column's non-empty sample cells, as the file has them. */
export function samples(sample: readonly (readonly string[])[], column: number, n = 3): string[] {
  return sample
    .flatMap((row) => {
      const cell = row[column]?.trim() ?? '';
      return cell === '' ? [] : [cell];
    })
    .slice(0, n);
}
