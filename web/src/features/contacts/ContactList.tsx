// The people and the organisations as tables (docs/SPEC.md R-3.3.6, R-5.1.10): search, filters by
// business line and relationship status, owner, country and deleted ones, all kept in the address;
// a page at a time with "Show more"; "New person" or "New organization" in the header and in the
// empty state, and beside it "Import a CSV" (R-5.1.20) of people or organisations into the line shown.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCustomFields } from '../../api/catalogue';
import type { Me, Schemas } from '../../api/client';
import { useAllBusinessLines, useBusinessLines, useMembers } from '../../api/queries';
import { Link, useSearchParams } from '../../app/router';
import { hasRoute } from '../../app/routes';
import { countryName, formatList } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import {
  Avatar,
  Badge,
  Button,
  buttonClass,
  Checkbox,
  FormField,
  LineBadge,
  Select,
  TextInput,
} from '../../ui/base';
import { EmptyState, PageHeader, Table, type Column } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { displayName } from '../../ui/people';
import { IMPORT_PATH, importStartPath } from '../import/links';
import { useAddressSearch } from '../records/useAddressSearch';
import { ALL_LINES, useSelectedLine } from '../shell/selectedLine';
import {
  contactPath,
  STATUSES,
  useContactList,
  type ContactFilters,
  type ContactKind,
  type Organisation,
  type Person,
  type Relationship,
} from './api';
import { CountrySelect } from './ContactFields';
import styles from './Contacts.module.css';
import { useContactLabels } from './labels';
import { missingRequired } from './missing';
import { NewContact } from './NewContact';
import { useDefaultCurrency } from './useDefaultCurrency';

type Row = Person | Organisation;
const ANY = '-';

/** The import (R-5.1.20), of the list's kind and into the line it shows, if it shows one. */
function importPath(kind: ContactKind, line: string | undefined): string {
  return importStartPath(kind === 'person' ? 'people' : 'organisations', line);
}

/**
 * The filters a list shows, from the address: `?q=`, `?line=` (a line's id or `all`; absent: the line
 * the switcher shows), `?status=`, `?owner=`, `?country=` and `?deleted=1`.
 */
export function filtersFrom(params: URLSearchParams, selectedLine: string): ContactFilters {
  const line = params.get('line') ?? selectedLine;
  const status = STATUSES.find((s) => s === params.get('status'));
  return {
    q: params.get('q') ?? undefined,
    businessLine: line === ALL_LINES ? undefined : line,
    status,
    owner: params.get('owner') ?? undefined,
    country: params.get('country') ?? undefined,
    deleted: params.get('deleted') === '1',
  };
}

/** Whether any filter narrows the list (an empty list then says "no matches", not "none yet"). */
export function narrowed(f: ContactFilters): boolean {
  return (
    (f.q ?? '').trim() !== '' ||
    f.businessLine !== undefined ||
    f.status !== undefined ||
    f.owner !== undefined ||
    f.country !== undefined ||
    f.deleted === true
  );
}

/**
 * A record's relationships as badges: the line's name and the status there, in the line's colours
 * (R-5.1.9, R-5.1.12). "Do not contact" keeps its danger badge, with the line's dot inside it.
 */
export function RelationshipBadges({
  relationships,
  lines,
}: {
  relationships: readonly Relationship[];
  /** The lines the reader can see; undefined while they load. */
  lines: readonly Schemas['BusinessLine'][] | undefined;
}) {
  const { t } = useTranslation('shell');
  const labels = useContactLabels();
  if (relationships.length === 0) return null;
  return (
    <span className={styles['badges']}>
      {relationships.map((r) => {
        const line = lines?.find((l) => l.id === r.businessLineId);
        // A line the reader cannot see is named as LineName names it (R-5.1.9), not left blank; while
        // the lines load, a neutral placeholder: not yet known is not "not available".
        const text = t('contacts.lineStatus', {
          line: line?.name ?? (lines === undefined ? '…' : t('common:records.unknownRecord')),
          status: labels.status(r.status),
        });
        if (r.status === 'do_not_contact') {
          return (
            <Badge key={r.id} tone="danger">
              {line === undefined ? (
                text
              ) : (
                <LineBadge colour={line.colour} variant="inline">
                  {text}
                </LineBadge>
              )}
            </Badge>
          );
        }
        if (line === undefined) {
          return (
            <Badge key={r.id} tone="neutral">
              {text}
            </Badge>
          );
        }
        return (
          <LineBadge key={r.id} colour={line.colour}>
            {text}
          </LineBadge>
        );
      })}
    </span>
  );
}

/**
 * The required fields a record has no value for (ingest and forms create records without them,
 * R-5.1.10), so members see whom to complete; nothing when none is missing.
 */
function MissingBadge({ labels }: { labels: readonly string[] }) {
  const { t } = useTranslation('shell');
  const { locale } = useLocale();
  if (labels.length === 0) return null;
  return (
    <Badge tone="warning">
      {t('contacts.missingFields', { count: labels.length, fields: formatList(locale, labels) })}
    </Badge>
  );
}

export function ContactList({ kind, me }: { kind: ContactKind; me: Me }) {
  const { t } = useTranslation('shell');
  const { locale } = useLocale();
  const labels = useContactLabels();
  const selected = useSelectedLine();
  const [params, setParams] = useSearchParams();
  const filters = filtersFrom(params, selected.line);
  const list = useContactList(kind, filters);
  const lines = useBusinessLines();
  const allLines = useAllBusinessLines();
  const members = useMembers();
  const custom = useCustomFields(kind);
  const currency = useDefaultCurrency();
  const [creating, setCreating] = useState({ open: false, session: 0 });
  const update = (next: Record<string, string | undefined>) => {
    setParams({ ...Object.fromEntries(params), ...next });
  };
  // The search box and ?q= follow each other.
  const [typed, setTyped] = useAddressSearch('q');

  const ns = kind === 'person' ? 'people' : 'organisations';
  const ownerName = (id: string | undefined) => {
    if (id === undefined) return '';
    const m = members.data?.find((x) => x.userId === id);
    return m === undefined ? '' : displayName(m);
  };
  const nameCell = (r: Row) => (
    <span className={styles['name']}>
      <Avatar name={r.name} size="sm" decorative />
      <Link to={contactPath(kind, r.id)} className={styles['link']}>
        {r.name}
      </Link>
      {r.deletedAt === undefined ? null : <Badge tone="warning">{t('contacts.deleted')}</Badge>}
      <MissingBadge labels={missingRequired(custom.data ?? [], r.custom).map((f) => f.label)} />
    </span>
  );
  const columns: Column<Row>[] = [
    { key: 'name', header: t(`contacts.${ns}.nameColumn`), cell: nameCell },
    kind === 'person'
      ? { key: 'email', header: t('contacts.columns.email'), cell: (r) => ('emails' in r ? r.emails[0] : '') }
      : {
          key: 'domain',
          header: t('contacts.columns.domain'),
          cell: (r) => ('domains' in r ? r.domains[0] : ''),
        },
    ...(kind === 'person'
      ? [
          {
            key: 'organisation',
            header: t('contacts.columns.organisation'),
            cell: (r: Row) =>
              'organisations' in r && r.organisations[0] !== undefined ? (
                <Link
                  to={contactPath('organisation', r.organisations[0].organisationId)}
                  className={styles['link']}
                >
                  {r.organisations[0].name}
                </Link>
              ) : null,
          },
        ]
      : []),
    {
      key: 'lines',
      header: t('contacts.columns.lines'),
      cell: (r) => <RelationshipBadges relationships={r.relationships} lines={allLines.data} />,
    },
    { key: 'owner', header: t('contacts.columns.owner'), cell: (r) => ownerName(r.ownerId) },
    {
      key: 'country',
      header: t('contacts.columns.country'),
      cell: (r) => (r.country === undefined ? '' : countryName(locale, r.country)),
    },
  ];
  const rows = list.data?.pages.flatMap((p) => p.rows) ?? [];
  const openNew = () => {
    setCreating((c) => ({ open: true, session: c.session + 1 }));
  };
  const newButton = (
    <Button variant="primary" onClick={openNew}>
      {t(`contacts.${ns}.new`)}
    </Button>
  );
  const clear = () => {
    setTyped('');
    setParams({ line: ALL_LINES });
  };
  return (
    <>
      <PageHeader
        title={t(`contacts.${ns}.title`)}
        description={t(`contacts.${ns}.description`)}
        actions={
          <>
            {hasRoute(IMPORT_PATH) ? (
              <Link to={importPath(kind, filters.businessLine)} className={buttonClass()}>
                {t('common:actions.importCsv')}
              </Link>
            ) : null}
            {newButton}
          </>
        }
      />
      <div className={styles['filters']} role="search" aria-label={t('contacts.filters.label')}>
        <FormField label={t(`contacts.${ns}.search`)} className={styles['search']}>
          <TextInput
            type="search"
            autoComplete="off"
            value={typed}
            onChange={(e) => {
              setTyped(e.target.value);
            }}
          />
        </FormField>
        <FormField label={t('contacts.filters.line')}>
          <Select
            options={[
              { value: ALL_LINES, label: t('contacts.filters.allLines') },
              ...(lines.data ?? []).map((l) => ({ value: l.id, label: l.name })),
            ]}
            value={filters.businessLine ?? ALL_LINES}
            onValueChange={(line) => {
              update({ line });
            }}
          />
        </FormField>
        <FormField label={t('contacts.filters.status')}>
          <Select
            options={[
              { value: ANY, label: t('contacts.filters.anyStatus') },
              ...STATUSES.map((s) => ({ value: s, label: labels.status(s) })),
            ]}
            value={filters.status ?? ANY}
            onValueChange={(status) => {
              update({ status: status === ANY ? undefined : status });
            }}
          />
        </FormField>
        <FormField label={t('contacts.filters.owner')}>
          <Select
            options={[
              { value: ANY, label: t('contacts.filters.anyOwner') },
              ...(members.data ?? []).map((m) => ({ value: m.userId, label: displayName(m) })),
            ]}
            value={filters.owner ?? ANY}
            onValueChange={(owner) => {
              update({ owner: owner === ANY ? undefined : owner });
            }}
          />
        </FormField>
        <CountrySelect
          label={t('contacts.filters.country')}
          noneLabel={t('contacts.filters.anyCountry')}
          value={filters.country ?? ''}
          onChange={(country) => {
            update({ country: country === '' ? undefined : country });
          }}
        />
        <Checkbox
          label={t('contacts.filters.deleted')}
          checked={filters.deleted === true}
          onCheckedChange={(checked) => {
            update({ deleted: checked === true ? '1' : undefined });
          }}
        />
      </div>
      {list.isError ? <ErrorMessage error={list.error} /> : null}
      <Table
        caption={t(`contacts.${ns}.title`)}
        columns={columns}
        rows={rows}
        rowKey={(r) => r.id}
        loading={list.isPending}
        empty={
          narrowed(filters) ? (
            <EmptyState
              title={t('contacts.filters.noMatches')}
              description={t('contacts.filters.noMatchesText')}
              action={<Button onClick={clear}>{t('contacts.filters.clear')}</Button>}
            />
          ) : (
            <EmptyState
              title={t(`contacts.${ns}.emptyTitle`)}
              description={t(`contacts.${ns}.emptyText`)}
              action={newButton}
            />
          )
        }
      />
      {list.hasNextPage ? (
        <div className={styles['more']}>
          <Button
            loading={list.isFetchingNextPage}
            onClick={() => {
              void list.fetchNextPage();
            }}
          >
            {t('contacts.showMore')}
          </Button>
        </div>
      ) : null}
      <NewContact
        key={creating.session}
        kind={kind}
        me={me}
        open={creating.open}
        onOpenChange={(open) => {
          setCreating((c) => ({ ...c, open }));
        }}
        currency={currency}
      />
    </>
  );
}
