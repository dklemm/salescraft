// The events of a record's history as sentences (docs/proposals/crm-core.md §3.5, docs/SPEC.md
// R-3.7.9): who did what, in the reader's language, then what changed, field by field, with values as
// people read them (members, countries, statuses, stages and custom fields by name; money in its
// currency), and the other records the command named, linked.
import { createContext, Fragment, useContext, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import {
  useAllCustomFields,
  useAllLostReasons,
  useAllPipelines,
  useAllProducts,
  useRecordName,
} from '../../api/catalogue';
import type { Schemas } from '../../api/client';
import { useAllBusinessLines, useMembers } from '../../api/queries';
import { Link, pathOf } from '../../app/router';
import { countryName, formatDateTime } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { displayName } from '../../ui/people';
import { isMoney } from '../records/CustomFieldInput';
import { CustomFieldValue, isEmptyValue, MoneyValue } from '../records/CustomFieldValue';
import type { Subject } from './api';
import styles from './Timeline.module.css';

type Event = Schemas['Event'];
type Change = Schemas['Change'];
type EntityRef = Schemas['EntityRef'];

/** What a sentence says about the record a command was about. */
type What = 'thisPerson' | 'thisOrganisation' | 'thisDeal' | 'person' | 'organisation' | 'deal';

/** The kind of record a command is about, from its name (`person.update` is about a person). */
function subjectOf(command: string): 'person' | 'organisation' | 'deal' | null {
  const prefix = command.split('.')[0];
  return prefix === 'person' || prefix === 'organisation' || prefix === 'deal' ? prefix : null;
}

const VERBS: Readonly<Record<string, string>> = {
  create: 'created',
  update: 'edited',
  delete: 'deleted',
  restore: 'restored',
};

/**
 * The catalogue key of an event's sentence and its values, or the fallback naming the command. Pure:
 * `own` says whether the command was about the record whose timeline shows it ("this person" rather
 * than "a person").
 */
export function sentenceOf(
  event: Pick<Event, 'command' | 'entities'>,
  subject: Subject,
): { key: string; values: Record<string, string> } {
  const [noun = '', verb = ''] = event.command.split('.');
  const kind = subjectOf(event.command);
  const own = kind === subject.type && event.entities.some((e) => e.type === kind && e.id === subject.id);
  const what: What | null =
    kind === null ? null : own ? (`this${kind.charAt(0).toUpperCase()}${kind.slice(1)}` as What) : kind;
  const line = event.entities.find((e) => e.type === 'relationship')?.businessLine ?? '';
  const generic = VERBS[verb];
  if (what !== null && generic !== undefined) return { key: generic, values: { what } };
  if (verb === 'merge' && (noun === 'person' || noun === 'organisation')) {
    return { key: 'merged', values: { kind: noun } };
  }
  switch (event.command) {
    case 'person.link_organisation':
      return { key: 'linked', values: {} };
    case 'person.unlink_organisation':
      return { key: 'unlinked', values: {} };
    case 'relationship.create':
      return { key: 'relationshipAdded', values: { line } };
    case 'relationship.update':
      return { key: 'relationshipChanged', values: { line } };
    case 'relationship.delete':
      return { key: 'relationshipRemoved', values: { line } };
    case 'deal.move':
      return { key: 'dealMoved', values: { what: what ?? 'deal' } };
    case 'deal.win':
      return { key: 'dealWon', values: { what: what ?? 'deal' } };
    case 'deal.lose':
      return { key: 'dealLost', values: { what: what ?? 'deal' } };
    case 'deal.reopen':
      return { key: 'dealReopened', values: { what: what ?? 'deal' } };
    case 'deal.add_person':
      return { key: 'dealPersonAdded', values: {} };
    case 'deal.remove_person':
      return { key: 'dealPersonRemoved', values: {} };
    default:
      return { key: 'other', values: { command: event.command } };
  }
}

/** The fields whose values are names of other things, by how they are named. */
const MEMBER_FIELDS = new Set(['ownerId', 'assigneeId']);

/** A deal's statuses, which share the field `status` with a relationship's. */
const DEAL_STATUSES = new Set(['open', 'won', 'lost']);

/** The prefix of a change to a person's role on a deal: `people.<personId>` (R-3.6.7). */
const PEOPLE_PREFIX = 'people.';

/** Fields whose values say nothing to a person: amounts without their currency, a board position. */
export function valuesHidden(field: string): boolean {
  return field.endsWith('Minor') || field === 'rank';
}

/** A name read from the server, "…" while it loads and "unknown" when it can't be read. */
function useNameOrPlaceholder(): (q: { data?: string | undefined; isError: boolean }) => string {
  const { t } = useTranslation('common');
  return (q) => q.data ?? (q.isError ? t('records.unknownRecord') : t('loading'));
}

/**
 * The names of the people and organisations an event named, as the timeline answered them with it
 * (R-3.7.9), by `type:id`: its changes and links name them without reading each record.
 */
const EventNames = createContext<ReadonlyMap<string, string>>(new Map());

function namesOf(entities: readonly EntityRef[]): ReadonlyMap<string, string> {
  return new Map(
    entities.flatMap((e) => (e.name === undefined || e.name === '' ? [] : [[`${e.type}:${e.id}`, e.name]])),
  );
}

/** A person's or an organisation's name: the one the event came with, else read (an older answer). */
function RecordName({ kind, id }: { kind: 'person' | 'organisation'; id: string }) {
  const known = useContext(EventNames).get(`${kind}:${id}`);
  return known === undefined ? <ReadName kind={kind} id={id} /> : <>{known}</>;
}

function ReadName({ kind, id }: { kind: 'person' | 'organisation'; id: string }) {
  const named = useNameOrPlaceholder();
  return <>{named(useRecordName(kind, id))}</>;
}

/** A name from a catalogue list (archived ones too), "…" while it loads, "unknown" when not in it. */
function useListedName(): (q: { isPending: boolean }, name: string | undefined) => string {
  const { t } = useTranslation('common');
  return (q, name) => name ?? (q.isPending ? t('loading') : t('records.unknownRecord'));
}

function LostReasonName({ id }: { id: string }) {
  const listed = useListedName();
  const reasons = useAllLostReasons();
  return <>{listed(reasons, reasons.data?.find((r) => r.id === id)?.label)}</>;
}

function ProductName({ id }: { id: string }) {
  const listed = useListedName();
  const products = useAllProducts();
  return <>{listed(products, products.data?.find((p) => p.id === id)?.name)}</>;
}

/** One value of a change as people read it; none at all as "none". */
function ChangeValue({ field, value }: { field: string; value: unknown }) {
  const { t } = useTranslation('common');
  const { locale } = useLocale();
  const members = useMembers();
  const pipelines = useAllPipelines();
  const listed = useListedName();
  const fields = useAllCustomFields();
  if (isEmptyValue(value)) return <span className={styles['muted']}>{t('timeline.change.none')}</span>;
  if (field.startsWith('custom.')) {
    const def = fields.data?.find((f) => f.key === field.slice('custom.'.length));
    if (def !== undefined) return <CustomFieldValue field={def} value={value} />;
  }
  if (typeof value === 'string') {
    const text = namedValue(field, value);
    if (text !== null) return text;
  }
  if (isMoney(value)) return <MoneyValue amountMinor={value.amountMinor} currency={value.currency} />;
  if (Array.isArray(value)) {
    return (
      <>
        {new Intl.ListFormat(locale, { type: 'unit', style: 'short' }).format(
          (value as unknown[]).map(listItem),
        )}
      </>
    );
  }
  if (typeof value === 'boolean') return <>{t('records.boolean', { value: String(value) })}</>;
  return <span className={styles['text']}>{typeof value === 'string' ? value : JSON.stringify(value)}</span>;

  /** A text value that names something: a member, a stage, a status, a time; null for plain text. */
  function namedValue(f: string, v: string) {
    if (MEMBER_FIELDS.has(f)) {
      const member = members.data?.find((m) => m.userId === v);
      return <>{member === undefined ? t('records.unknownRecord') : displayName(member)}</>;
    }
    if (f === 'stageId') {
      const stage = (pipelines.data ?? []).flatMap((p) => p.stages).find((s) => s.id === v);
      return <>{listed(pipelines, stage?.name)}</>;
    }
    if (f === 'pipelineId') return <>{listed(pipelines, pipelines.data?.find((p) => p.id === v)?.name)}</>;
    if (f === 'organisationId') return <RecordName kind="organisation" id={v} />;
    if (f === 'lostReasonId') return <LostReasonName id={v} />;
    if (f === 'motion.productId') return <ProductName id={v} />;
    if (f === 'country') return <>{countryName(locale, v)}</>;
    if (f === 'status' && DEAL_STATUSES.has(v)) return <>{t(`shell:contacts.deals.status.${v}`)}</>;
    if (f === 'status' || f === 'contactBasis') {
      const ns = f === 'status' ? 'statuses' : 'bases';
      return <>{t(`shell:contacts.${ns}.${v}`, { defaultValue: v })}</>;
    }
    if (f.startsWith(PEOPLE_PREFIX)) return <>{t(`timeline.values.role.${v}`, { defaultValue: v })}</>;
    if (f === 'motion.feeType' || f === 'motion.rateUnit') {
      return <>{t(`timeline.values.${f.slice('motion.'.length)}.${v}`, { defaultValue: v })}</>;
    }
    if (f.endsWith('At') && !Number.isNaN(Date.parse(v))) {
      return <time dateTime={v}>{formatDateTime(locale, v)}</time>;
    }
    return null;
  }
}

/** One item of a list value: a phone by its number, an organisation by its name, else as text. */
function listItem(v: unknown): string {
  if (typeof v === 'object' && v !== null && 'number' in v) return String(v.number);
  if (typeof v === 'object' && v !== null && 'name' in v && typeof v.name === 'string') return v.name;
  return typeof v === 'string' ? v : JSON.stringify(v);
}

/** A field's name in a change: the catalogue's for the API's fields, a custom field's label. */
function useFieldName(): (field: string) => string {
  const { t, i18n } = useTranslation('common');
  const fields = useAllCustomFields();
  return (field) => {
    if (field.startsWith('custom.')) {
      return fields.data?.find((f) => f.key === field.slice('custom.'.length))?.label ?? field;
    }
    const key = `timeline.fields.${field}`;
    return i18n.exists(key, { ns: 'common' }) ? t(key) : field;
  };
}

/** A change's field as people read it; a person's role on a deal names the person (people.<id>). */
function FieldName({ field }: { field: string }) {
  const name = useFieldName();
  if (field.startsWith(PEOPLE_PREFIX)) return <PersonRole id={field.slice(PEOPLE_PREFIX.length)} />;
  return <>{name(field)}</>;
}

function PersonRole({ id }: { id: string }) {
  const { t } = useTranslation('common');
  const known = useContext(EventNames).get(`person:${id}`);
  if (known !== undefined) return <>{t('timeline.change.personRole', { name: known })}</>;
  return <ReadPersonRole id={id} />;
}

function ReadPersonRole({ id }: { id: string }) {
  const { t } = useTranslation('common');
  const named = useNameOrPlaceholder();
  return <>{t('timeline.change.personRole', { name: named(useRecordName('person', id)) })}</>;
}

/** What marks where a message's elements go (an invisible separator, which no message holds). */
const MARK = '\u2063';

/** The values that mark the placeholders `names` in a message, for withElements to replace. */
export function marks(names: readonly string[]): Record<string, string> {
  return Object.fromEntries(names.map((n) => [n, `${MARK}${n}${MARK}`]));
}

/**
 * A message written with marks() as its values, its placeholders replaced by elements: the catalogue's
 * own words and signs stay around them (French spaces its colon), each element in its place.
 */
export function withElements(text: string, elements: Readonly<Record<string, ReactNode>>): ReactNode[] {
  return text
    .split(new RegExp(`${MARK}(\\w+)${MARK}`, 'u'))
    .map((part, i) => (i % 2 === 1 ? <Fragment key={part}>{elements[part]}</Fragment> : part));
}

/**
 * What changed, field by field: "Title: Sales → Head of sales". An amount in minor units is no value
 * a person reads without its currency, nor a position on the board, so such a field is named without
 * its values.
 */
export function Changes({
  changes,
  entities = [],
}: {
  changes: readonly Change[];
  /** The records the event named, with their names. */
  entities?: readonly EntityRef[];
}) {
  const { t } = useTranslation('common');
  if (changes.length === 0) return null;
  return (
    <EventNames.Provider value={namesOf(entities)}>
      <ul className={styles['changes']} aria-label={t('timeline.change.label')}>
        {changes.map((c) => {
          const field = (
            <span className={styles['field']}>
              <FieldName field={c.field} />
            </span>
          );
          return (
            <li key={c.field}>
              {valuesHidden(c.field)
                ? field
                : withElements(t('timeline.change.entry', marks(['field', 'from', 'to'])), {
                    field,
                    from: <ChangeValue field={c.field} value={c.from} />,
                    to: <ChangeValue field={c.field} value={c.to} />,
                  })}
            </li>
          );
        })}
      </ul>
    </EventNames.Provider>
  );
}

/** The records an event named besides the one whose timeline shows it, as links. */
export function Related({ event, subject }: { event: Event; subject: Subject }) {
  const others = event.entities.filter(
    (e): e is EntityRef & { type: 'person' | 'organisation' } =>
      (e.type === 'person' || e.type === 'organisation') && e.id !== subject.id,
  );
  if (others.length === 0) return null;
  return (
    <span className={styles['related']}>
      <EventNames.Provider value={namesOf(event.entities)}>
        {others.map((e) => (
          <Link
            key={`${e.type}-${e.id}`}
            to={pathOf(e.type === 'person' ? '/people/:id' : '/organisations/:id', { id: e.id })}
            className={styles['link']}
          >
            <RecordName kind={e.type} id={e.id} />
          </Link>
        ))}
      </EventNames.Provider>
    </span>
  );
}

/** An event's sentence: the actor's name, then what they did, in the reader's language. */
export function useEventSentence(subject: Subject): (event: Event, actor: string) => string {
  const { t } = useTranslation('common');
  const lines = useAllBusinessLines();
  return (event, actor) => {
    const { key, values } = sentenceOf(event, subject);
    const line =
      values['line'] === undefined
        ? {}
        : {
            line: lines.data?.find((l) => l.id === values['line'])?.name ?? t('records.unknownRecord'),
          };
    return t(`timeline.events.${key}`, { ...values, ...line, actor });
  };
}
