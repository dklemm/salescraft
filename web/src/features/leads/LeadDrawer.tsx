// A lead in the side drawer (docs/proposals/inbound.md §3 "Web", docs/SPEC.md R-5.1.18): its line and
// status, its person and organisation (links to their pages), its score (editable), whether a PQL rule
// matched it and which, a disqualification's reason and note, the deal it became, its tags, attribution
// and consent as captured, its product's signals (data, shown as text), the triage actions its
// status allows, and "Log touch" for its person (else its organisation) in its line (R-5.1.21).
import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import { useBusinessLines, useMembers } from '../../api/queries';
import { Link } from '../../app/router';
import { formatDateTime } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { Badge, Button, FormField, TextInput } from '../../ui/base';
import { cx } from '../../ui/base/cx';
import { DescriptionList, type Description } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { Drawer, useToast } from '../../ui/overlay';
import { displayName } from '../../ui/people';
import { contactPath } from '../contacts/api';
import { dealPath } from '../deals/api';
import { useSignalTypeLabel } from '../integrations/labels';
import { usePqlRules } from '../integrations/pql';
import { LogTouchButton } from '../lists/LogTouch';
import { LineName } from '../records/dialogs';
import { leadChanges, useLead, useLeadSignals, type Lead, type Signal } from './api';
import styles from './Leads.module.css';
import { statusTone, useLeadErrors, useLeadLabels } from './labels';

/** What the drawer's buttons do; the page holds the dialogs. */
export interface LeadActions {
  qualify: (lead: Lead) => void;
  disqualify: (lead: Lead) => void;
  convert: (lead: Lead) => void;
  assign: (lead: Lead) => void;
  reopen: (lead: Lead) => void;
}

/**
 * The triage actions in the one order the drawer's buttons, the row menu and the palette show them, with
 * their keys on the inbox. Convert is `v`, not the proposal's `c`: `c` starts quick add's `c d`, `c p`,
 * `c o` and `c a` (R-5.1.16), which a `c` of its own would shadow on that page
 * (docs/assumptions/inbound.md).
 */
export const TRIAGE: readonly { action: keyof LeadActions; key?: string }[] = [
  { action: 'qualify', key: 'q' },
  { action: 'disqualify', key: 'd' },
  { action: 'convert', key: 'v' },
  { action: 'assign', key: 'a' },
  { action: 'reopen' },
];

/** Which triage actions a lead's status allows (R-3.5.3); none on a deleted lead. */
export function allowed(lead: Pick<Lead, 'status' | 'deletedAt'>) {
  const open = lead.deletedAt === undefined;
  const triage = open && (lead.status === 'new' || lead.status === 'qualified');
  return {
    qualify: open && lead.status === 'new',
    disqualify: triage,
    convert: triage,
    reopen: open && lead.status === 'disqualified',
    assign: open,
  };
}

/** The score as typed: a whole number from 0 to 100, empty for none, or not a score at all. */
export function parseScore(text: string): number | null | undefined {
  const trimmed = text.trim();
  if (trimmed === '') return null;
  if (!/^\d{1,3}$/.test(trimmed)) return undefined;
  const n = Number(trimmed);
  return n <= 100 ? n : undefined;
}

interface LeadDrawerProps {
  /** The lead as the list shows it; the drawer reads it again. */
  lead: Lead | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  actions: LeadActions;
}

export function LeadDrawer({ lead: listed, open, onOpenChange, actions }: LeadDrawerProps) {
  const errors = useLeadErrors();
  const detail = useLead(listed?.id ?? null, listed ?? undefined);
  const lead = detail.data ?? listed;
  if (lead === null) return null;
  return (
    <Drawer open={open} onOpenChange={onOpenChange} title={lead.title}>
      <LeadBody lead={lead} actions={actions} />
      {detail.isError ? <ErrorMessage error={detail.error} messages={errors} /> : null}
    </Drawer>
  );
}

function LeadBody({ lead, actions }: { lead: Lead; actions: LeadActions }) {
  const { t } = useTranslation('leads');
  const { locale } = useLocale();
  const labels = useLeadLabels();
  const lines = useBusinessLines();
  const members = useMembers();
  const can = allowed(lead);
  // The move that takes the lead on: qualifying a new one, else converting it.
  const main = can.qualify ? 'qualify' : can.convert ? 'convert' : undefined;
  const owner = members.data?.find((m) => m.userId === lead.ownerId);
  const dash = <span className={styles['muted']}>{t('drawer.none')}</span>;
  // Whom a touch for the lead reaches: its person, else its organisation.
  const reached =
    lead.person === undefined
      ? lead.organisation === undefined
        ? undefined
        : { kind: 'organisation' as const, ...lead.organisation, deleted: lead.organisation.deleted === true }
      : { kind: 'person' as const, ...lead.person, deleted: lead.person.deleted === true };
  const contact = (kind: 'person' | 'organisation'): ReactNode => {
    const c = kind === 'person' ? lead.person : lead.organisation;
    if (c === undefined) return dash;
    const extra = kind === 'person' ? c.email : c.domain;
    return (
      <span className={styles['contact']}>
        <Link to={contactPath(kind, c.id)} className={styles['link']}>
          {c.name}
        </Link>
        {extra === undefined ? null : <span className={styles['muted']}>{extra}</span>}
        {c.deleted === true ? <Badge tone="warning">{t('drawer.deleted')}</Badge> : null}
      </span>
    );
  };
  const items: Description[] = [
    {
      key: 'line',
      term: t('drawer.line'),
      details: <LineName line={lines.data?.find((l) => l.id === lead.businessLineId)} />,
    },
    {
      key: 'status',
      term: t('drawer.status'),
      details: (
        <span className={styles['badges']}>
          <Badge tone={statusTone[lead.status]}>{labels.status(lead.status)}</Badge>
          {lead.deletedAt === undefined ? null : <Badge tone="warning">{t('drawer.deleted')}</Badge>}
        </span>
      ),
    },
    { key: 'person', term: t('drawer.person'), details: contact('person') },
    { key: 'organisation', term: t('drawer.organisation'), details: contact('organisation') },
    { key: 'owner', term: t('drawer.owner'), details: owner === undefined ? dash : displayName(owner) },
    { key: 'source', term: t('drawer.source'), details: labels.source(lead.source) },
    {
      key: 'created',
      term: t('drawer.created'),
      details: new Intl.DateTimeFormat(locale, { dateStyle: 'medium' }).format(new Date(lead.createdAt)),
    },
    { key: 'pql', term: t('drawer.pql'), details: <PqlMatch lead={lead} /> },
    ...(lead.tags.length > 0 ? [{ key: 'tags', term: t('drawer.tags'), details: lead.tags.join(', ') }] : []),
    ...(lead.disqualifyReason === undefined
      ? []
      : [
          {
            key: 'reason',
            term: t('drawer.reason'),
            details: (
              <span className={styles['stack']}>
                <span>{labels.reason(lead.disqualifyReason)}</span>
                {lead.disqualifyNote === undefined ? null : (
                  <span className={styles['muted']}>{lead.disqualifyNote}</span>
                )}
              </span>
            ),
          },
        ]),
    ...(lead.convertedDealId === undefined
      ? []
      : [
          {
            key: 'deal',
            term: t('drawer.deal'),
            details: (
              <Link to={dealPath(lead.convertedDealId)} className={styles['link']}>
                {t('convert.openDeal')}
              </Link>
            ),
          },
        ]),
  ];
  return (
    <div className={styles['drawer']}>
      <div className={styles['actions']}>
        {TRIAGE.filter(({ action }) => can[action]).map(({ action }) => (
          <Button
            key={action}
            variant={action === main ? 'primary' : action === 'assign' ? 'ghost' : 'secondary'}
            onClick={() => {
              actions[action](lead);
            }}
          >
            {t(`actions.${action}`)}
          </Button>
        ))}
        {reached === undefined ? null : (
          <LogTouchButton
            variant="ghost"
            target={reached}
            line={lead.businessLineId}
            disabled={lead.deletedAt !== undefined || reached.deleted}
          />
        )}
      </div>
      <DescriptionList items={items} />
      <ScoreField key={`${lead.id}-${String(lead.version)}`} lead={lead} />
      <Captured lead={lead} />
      {lead.productId === undefined ? null : <Signals lead={lead} />}
    </div>
  );
}

/** Whether PQL rules matched the lead: how many, its PQL score, and the rules' names (R-3.10.10). */
function PqlMatch({ lead }: { lead: Lead }) {
  const { t } = useTranslation('leads');
  const { locale } = useLocale();
  const rules = usePqlRules(lead.pql ? lead.productId : undefined);
  if (!lead.pql) return <>{t('drawer.pqlNone')}</>;
  const names = (rules.data ?? []).filter((r) => lead.pqlRuleIds.includes(r.id)).map((r) => r.name);
  return (
    <span className={styles['stack']}>
      <span>{t('drawer.pqlMatched', { count: lead.pqlRuleIds.length, score: lead.pqlScore ?? 0 })}</span>
      {names.length === 0 ? null : (
        <span className={cx(styles['muted'], styles['data'])}>
          {new Intl.ListFormat(locale, { type: 'conjunction' }).format(names)}
        </span>
      )}
    </span>
  );
}

/** A signal's properties as text: "plan: trial · seats: 3" (data, never markup or links). */
export function propertiesText(properties: Signal['properties']): string {
  return Object.entries(properties)
    .map(([key, value]) => `${key}: ${typeof value === 'string' ? value : JSON.stringify(value)}`)
    .join(' · ');
}

/**
 * What the lead's person did in its product (R-3.10.7): the 50 newest signals, each with its type, when
 * it happened and its properties, as the product sent them (shown as text).
 */
function Signals({ lead }: { lead: Lead }) {
  const { t } = useTranslation('leads');
  const { locale } = useLocale();
  const signals = useLeadSignals(lead.id);
  const typeLabel = useSignalTypeLabel();
  const id = `${lead.id}-signals`;
  return (
    <section className={styles['section']} aria-labelledby={id}>
      <h3 id={id} className={styles['sectionTitle']}>
        {t('signals.title')}
      </h3>
      {signals.isError ? <ErrorMessage error={signals.error} /> : null}
      {signals.data?.length === 0 ? <p className={styles['muted']}>{t('signals.none')}</p> : null}
      {signals.data === undefined || signals.data.length === 0 ? null : (
        <ol className={styles['signals']}>
          {signals.data.map((s) => {
            const properties = propertiesText(s.properties);
            return (
              <li key={s.id} className={styles['signal']}>
                <span className={cx(styles['signalType'], styles['data'])}>{typeLabel(s.type)}</span>
                <time dateTime={s.occurredAt} className={styles['muted']}>
                  {formatDateTime(locale, s.occurredAt)}
                </time>
                {properties === '' ? null : (
                  <span className={cx(styles['muted'], styles['data'])}>{properties}</span>
                )}
              </li>
            );
          })}
        </ol>
      )}
    </section>
  );
}

/** The score a person sets (0–100, or none), with who set it; one lead.set_score with the version read. */
function ScoreField({ lead }: { lead: Lead }) {
  const { t } = useTranslation('leads');
  const toast = useToast();
  const errors = useLeadErrors();
  const members = useMembers();
  const save = useCommand('/v1/commands/lead.set_score', leadChanges);
  const [text, setText] = useState(lead.score === undefined ? '' : String(lead.score));
  const score = parseScore(text);
  const same = score === (lead.score ?? null);
  const by = lead.scoreBy;
  const setterName = (m: Parameters<typeof displayName>[0] | undefined) =>
    m === undefined ? t('common:timeline.actor.someone') : displayName(m);
  const setter =
    by === undefined
      ? undefined
      : by.kind === 'user'
        ? setterName(members.data?.find((m) => m.userId === by.id))
        : t(`common:timeline.actor.${by.kind}`);
  return (
    <form
      className={styles['score']}
      onSubmit={(e) => {
        e.preventDefault();
        if (score === undefined || same || lead.deletedAt !== undefined) return;
        save.mutate(
          { body: { leadId: lead.id, ...(score !== null && { score }) }, version: lead.version },
          {
            onSuccess: () => {
              toast.success(score === null ? t('score.cleared') : t('score.done', { score }));
            },
          },
        );
      }}
    >
      <FormField
        label={t('score.label')}
        hint={setter === undefined ? t('score.hint') : t('score.setBy', { name: setter })}
        error={score === undefined ? t('score.invalid') : undefined}
      >
        <TextInput
          inputMode="numeric"
          value={text}
          disabled={lead.deletedAt !== undefined}
          onChange={(e) => {
            setText(e.target.value);
          }}
        />
      </FormField>
      <Button type="submit" loading={save.isPending} disabled={score === undefined || same}>
        {t('score.save')}
      </Button>
      {save.error === null ? null : <ErrorMessage error={save.error} messages={errors} />}
    </form>
  );
}

/** Where the lead came from and the consent it came with, as captured: text, never links or markup. */
function Captured({ lead }: { lead: Lead }) {
  const { t } = useTranslation('leads');
  const { locale } = useLocale();
  const a = lead.attribution;
  const fields: [string, string | undefined][] = [
    ['pageUrl', a.pageUrl],
    ['referrer', a.referrer],
    ['utmSource', a.utmSource],
    ['utmMedium', a.utmMedium],
    ['utmCampaign', a.utmCampaign],
    ['utmTerm', a.utmTerm],
    ['utmContent', a.utmContent],
  ];
  const attribution = fields.flatMap(([key, value]) =>
    value === undefined
      ? []
      : [{ key, term: t(`attribution.${key}`), details: <span className={styles['data']}>{value}</span> }],
  );
  const c = lead.consent;
  const consent: Description[] =
    c === undefined
      ? []
      : [
          {
            key: 'wording',
            term: t('consent.wording'),
            details: <span className={styles['data']}>{c.wording}</span>,
          },
          ...(c.givenAt === undefined
            ? []
            : [
                {
                  key: 'givenAt',
                  term: t('consent.givenAt'),
                  details: new Intl.DateTimeFormat(locale, {
                    dateStyle: 'medium',
                    timeStyle: 'short',
                  }).format(new Date(c.givenAt)),
                },
              ]),
          ...(c.sourceUrl === undefined
            ? []
            : [
                {
                  key: 'sourceUrl',
                  term: t('consent.sourceUrl'),
                  details: <span className={styles['data']}>{c.sourceUrl}</span>,
                },
              ]),
        ];
  return (
    <>
      <section className={styles['section']} aria-labelledby={`${lead.id}-attribution`}>
        <h3 id={`${lead.id}-attribution`} className={styles['sectionTitle']}>
          {t('attribution.title')}
        </h3>
        {attribution.length === 0 ? (
          <p className={styles['muted']}>{t('attribution.none')}</p>
        ) : (
          <DescriptionList items={attribution} />
        )}
      </section>
      <section className={styles['section']} aria-labelledby={`${lead.id}-consent`}>
        <h3 id={`${lead.id}-consent`} className={styles['sectionTitle']}>
          {t('consent.title')}
        </h3>
        {consent.length === 0 ? (
          <p className={styles['muted']}>{t('consent.none')}</p>
        ) : (
          <DescriptionList items={consent} />
        )}
      </section>
    </>
  );
}
