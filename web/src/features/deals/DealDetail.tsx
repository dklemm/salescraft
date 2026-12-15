// A deal's page (`/deals/:id`, docs/proposals/crm-core.md §3.5, docs/SPEC.md R-5.1.14): the header with
// its title, value and status, Won / Lost / Reopen, Edit and Delete; the stage bar; beside the main column
// its value with the motion's fields (edited with the value live), its details and custom fields, and its
// people with their roles; in the main column the composer and the timeline. A deleted deal says so, with
// Restore, and changes nothing else.
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useAllPipelines, useAllProducts, useCommand, useCustomFields } from '../../api/catalogue';
import { ApiError, type Me } from '../../api/client';
import { useAllBusinessLines, useMembers } from '../../api/queries';
import { useAllLostReasons } from '../../api/catalogue';
import { Link, pathOf } from '../../app/router';
import { formatDate, formatDay, formatInteger } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { Badge, Button, Card, Icon, IconButton } from '../../ui/base';
import { DescriptionList, EmptyState, PageHeader, type Description } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { Confirm, Menu, MenuItem, useToast } from '../../ui/overlay';
import { displayName } from '../../ui/people';
import { customFieldItems, MoneyValue } from '../records/CustomFieldValue';
import { LineName } from '../records/dialogs';
import { formatDecimal } from '../records/money';
import { Composer } from '../timeline/Composer';
import { Timeline } from '../timeline/Timeline';
import { dealChanges, useDeal, type Deal } from './api';
import { DealFlags } from './DealCard';
import { EditDeal, EditValue } from './DealDialogs';
import { DealPeople } from './DealPeople';
import styles from './Deals.module.css';
import { statusTone, useDealErrors, useDealLabels } from './labels';
import { LostDialog } from './LostDialog';
import { AMOUNT_FIELDS, type Motion } from './motionValue';
import { StageBar } from './StageBar';

type Editor = 'details' | 'value' | 'lost' | null;

export function DealDetail({ me, id }: { me: Me; id: string }) {
  const { t } = useTranslation('deals');
  const deal = useDeal(id);
  if (deal.isPending) return <p className={styles['muted']}>{t('common:loading')}</p>;
  if (deal.isError) {
    return deal.error instanceof ApiError && deal.error.status === 404 ? (
      <EmptyState
        title={t('page.missing')}
        description={t('page.missingText')}
        action={
          <Link to="/deals" className={styles['link']}>
            {t('page.toBoard')}
          </Link>
        }
      />
    ) : (
      <ErrorMessage error={deal.error} />
    );
  }
  return <DealPage deal={deal.data} me={me} />;
}

function DealPage({ deal, me }: { deal: Deal; me: Me }) {
  const { t } = useTranslation('deals');
  const toast = useToast();
  const errors = useDealErrors();
  const labels = useDealLabels();
  const pipelines = useAllPipelines();
  const lines = useAllBusinessLines();
  const [editor, setEditor] = useState<{ which: Editor; session: number }>({ which: null, session: 0 });
  const [deleting, setDeleting] = useState(false);
  const win = useCommand('/v1/commands/deal.win', dealChanges);
  const reopen = useCommand('/v1/commands/deal.reopen', dealChanges);
  const remove = useCommand('/v1/commands/deal.delete', dealChanges);
  const open = (which: Editor) => {
    setEditor((e) => ({ which, session: e.session + 1 }));
  };
  const close = (next: boolean) => {
    if (!next) setEditor((e) => ({ ...e, which: null }));
  };
  const pipeline = pipelines.data?.find((p) => p.id === deal.pipelineId);
  const line = lines.data?.find((l) => l.id === deal.businessLineId);
  const deleted = deal.deletedAt !== undefined;
  const isOpen = deal.status === 'open';
  const statusError = win.error ?? reopen.error;
  const subject = { type: 'deal' as const, id: deal.id, line: deal.businessLineId };
  return (
    <>
      <PageHeader
        title={deal.title}
        description={
          <span className={styles['headline']}>
            <LineName line={line} />
            {pipeline === undefined ? null : <span>{pipeline.name}</span>}
            <span className={styles['headValue']}>
              <MoneyValue amountMinor={deal.valueMinor} currency={deal.currency} />
            </span>
            <Badge tone={statusTone[deal.status]}>{labels.status(deal.status)}</Badge>
          </span>
        }
        actions={
          deleted ? undefined : (
            <>
              {isOpen ? (
                <>
                  <Button
                    loading={win.isPending}
                    onClick={() => {
                      win.mutate(
                        { body: { dealId: deal.id }, version: deal.version },
                        {
                          onSuccess: () => {
                            toast.success(t('won.done', { title: deal.title }));
                          },
                        },
                      );
                    }}
                  >
                    {t('won.action')}
                  </Button>
                  <Button
                    variant="danger"
                    onClick={() => {
                      open('lost');
                    }}
                  >
                    {t('lost.action')}
                  </Button>
                </>
              ) : (
                <Button
                  loading={reopen.isPending}
                  onClick={() => {
                    reopen.mutate(
                      { body: { dealId: deal.id }, version: deal.version },
                      {
                        onSuccess: () => {
                          toast.success(t('reopen.done', { title: deal.title }));
                        },
                      },
                    );
                  }}
                >
                  {t('reopen.action')}
                </Button>
              )}
              <Button
                onClick={() => {
                  open('details');
                }}
              >
                {t('page.edit')}
              </Button>
              <Menu
                align="end"
                trigger={
                  <IconButton label={t('page.more')} icon={<Icon.Ellipsis size={16} />} variant="secondary" />
                }
              >
                <MenuItem
                  tone="danger"
                  onSelect={() => {
                    setDeleting(true);
                  }}
                >
                  {t('page.delete')}
                </MenuItem>
              </Menu>
            </>
          )
        }
      />
      {deleted ? <DeletedBanner deal={deal} /> : null}
      {!deleted && !isOpen ? <ClosedBanner deal={deal} /> : null}
      {statusError === null ? null : <ErrorMessage error={statusError} messages={errors} />}
      {pipeline === undefined ? null : <StageBar deal={deal} stages={pipeline.stages} />}
      <div className={styles['page']}>
        <div className={styles['side']}>
          <ValuePanel
            deal={deal}
            readOnly={deleted}
            onEdit={() => {
              open('value');
            }}
          />
          <DetailsPanel deal={deal} />
          <Card>
            <DealPeople deal={deal} readOnly={deleted} />
          </Card>
        </div>
        <div className={styles['main']}>
          {deleted ? null : <Composer subject={subject} me={me} />}
          <Timeline subject={subject} me={me} readOnly={deleted} />
        </div>
      </div>
      {editor.which === 'details' ? (
        <EditDeal key={editor.session} deal={deal} open onOpenChange={close} />
      ) : null}
      {editor.which === 'value' ? (
        <EditValue key={editor.session} deal={deal} open onOpenChange={close} />
      ) : null}
      {editor.which === 'lost' ? (
        <LostDialog key={editor.session} deal={deal} me={me} open onOpenChange={close} />
      ) : null}
      <Confirm
        open={deleting}
        onOpenChange={(next) => {
          setDeleting(next);
          if (!next) remove.reset();
        }}
        title={t('page.deleteTitle', { title: deal.title })}
        description={t('page.deleteText')}
        confirmLabel={t('page.delete')}
        onConfirm={() =>
          remove.mutateAsync({ body: { dealId: deal.id }, version: deal.version }).then(() => {
            toast.success(t('page.deleted', { title: deal.title }));
          })
        }
      >
        {remove.error === null ? null : <ErrorMessage error={remove.error} messages={errors} />}
      </Confirm>
    </>
  );
}

/** A won or lost deal: when, and why it was lost. */
function ClosedBanner({ deal }: { deal: Deal }) {
  const { t } = useTranslation('deals');
  const { locale } = useLocale();
  const reasons = useAllLostReasons();
  if (deal.status === 'won') {
    return (
      <p className={styles['banner']} role="status">
        {t('won.on', { date: formatDate(locale, deal.wonAt ?? deal.createdAt) })}
      </p>
    );
  }
  const reason = reasons.data?.find((r) => r.id === deal.lostReasonId)?.label;
  return (
    <div className={styles['banner']} role="status">
      <p className={styles['bannerText']}>
        {t('lost.on', { date: formatDate(locale, deal.lostAt ?? deal.createdAt) })}
        {reason === undefined ? null : ` ${t('lost.because', { reason })}`}
      </p>
      {deal.lostComment === undefined ? null : <p className={styles['quote']}>{deal.lostComment}</p>}
    </div>
  );
}

/** A deleted deal: when, and Restore. */
function DeletedBanner({ deal }: { deal: Deal }) {
  const { t } = useTranslation('deals');
  const { locale } = useLocale();
  const toast = useToast();
  const errors = useDealErrors();
  const restore = useCommand('/v1/commands/deal.restore', dealChanges);
  return (
    <div className={styles['banner']} role="status">
      <span>{t('page.deletedOn', { date: formatDate(locale, deal.deletedAt ?? deal.createdAt) })}</span>
      <Button
        variant="primary"
        loading={restore.isPending}
        onClick={() => {
          restore.mutate(
            { body: { dealId: deal.id }, version: deal.version },
            {
              onSuccess: () => {
                toast.success(t('page.restored', { title: deal.title }));
              },
            },
          );
        }}
      >
        {t('page.restore')}
      </Button>
      {restore.error === null ? null : <ErrorMessage error={restore.error} messages={errors} />}
    </div>
  );
}

const AMOUNTS: readonly (keyof Motion)[] = AMOUNT_FIELDS;
const COUNTS: readonly (keyof Motion)[] = ['seats', 'retainerMonths', 'termMonths'];
const DATES: readonly (keyof Motion)[] = ['expectedStart', 'trialStart', 'trialEnd'];

/** The deal's value, weighted value and TCV as the server computed them, and the motion's fields. */
function ValuePanel({ deal, readOnly, onEdit }: { deal: Deal; readOnly: boolean; onEdit: () => void }) {
  const { t } = useTranslation('deals');
  const { locale } = useLocale();
  const products = useAllProducts();
  const headingId = useId();
  const money = (minor: number) => <MoneyValue amountMinor={minor} currency={deal.currency} />;
  const shown = (key: keyof Motion, value: NonNullable<Motion[keyof Motion]>) => {
    if (AMOUNTS.includes(key) && typeof value === 'number') return money(value);
    if (COUNTS.includes(key) && typeof value === 'number') return formatInteger(locale, value);
    if (DATES.includes(key) && typeof value === 'string') return formatDay(locale, value);
    if (key === 'estimatedUnits' && typeof value === 'string') return formatDecimal(locale, value);
    if (key === 'feeType' || key === 'rateUnit') return t(`common:timeline.values.${key}.${String(value)}`);
    if (key === 'productId')
      return products.data?.find((p) => p.id === value)?.name ?? t('common:records.unknownRecord');
    return String(value);
  };
  const motionItems: Description[] = (Object.entries(deal.motion) as [keyof Motion, Motion[keyof Motion]][])
    .filter((entry): entry is [keyof Motion, NonNullable<Motion[keyof Motion]>] => entry[1] !== undefined)
    .map(([key, value]) => ({
      key,
      term: t(`common:timeline.fields.motion.${key}`),
      details: shown(key, value),
    }));
  const items: Description[] = [
    {
      key: 'value',
      term: t(deal.motionType === 'saas_sales' ? 'motion.arr' : 'motion.value'),
      details: money(deal.valueMinor),
    },
    {
      key: 'weighted',
      term: t('motion.weighted', { probability: deal.winProbability }),
      details: money(deal.weightedValueMinor),
    },
    ...(deal.tcvMinor === undefined
      ? []
      : [{ key: 'tcv', term: t('motion.tcv'), details: money(deal.tcvMinor) }]),
    ...motionItems,
  ];
  const missing = deal.valueIncomplete.map((name) => t(`common:timeline.fields.motion.${name}`));
  return (
    <Card>
      <section aria-labelledby={headingId} className={styles['panel']}>
        <div className={styles['panelHead']}>
          <h2 id={headingId} className={styles['panelTitle']}>
            {t('value.title')}
          </h2>
          {readOnly ? null : (
            <Button size="sm" onClick={onEdit}>
              {t('value.edit')}
            </Button>
          )}
        </div>
        <DescriptionList layout="stacked" items={items} />
        {missing.length > 0 ? (
          <p className={styles['muted']}>
            {t('motion.incomplete', {
              fields: new Intl.ListFormat(locale, { type: 'conjunction' }).format(missing),
            })}
          </p>
        ) : null}
      </section>
    </Card>
  );
}

/** Organisation, owner, expected close, tags, flags and the deal's custom fields. */
function DetailsPanel({ deal }: { deal: Deal }) {
  const { t } = useTranslation('deals');
  const { locale } = useLocale();
  const members = useMembers();
  const custom = useCustomFields('deal', deal.businessLineId);
  const headingId = useId();
  const none = t('common:records.empty');
  const owner = members.data?.find((m) => m.userId === deal.ownerId);
  const items: Description[] = [
    {
      key: 'organisation',
      term: t('fields.organisation'),
      details:
        deal.organisationId === undefined ? (
          none
        ) : (
          <Link to={pathOf('/organisations/:id', { id: deal.organisationId })} className={styles['link']}>
            {deal.organisationName ?? t('common:records.unknownRecord')}
          </Link>
        ),
    },
    {
      key: 'owner',
      term: t('fields.owner'),
      details: owner === undefined ? t('common:records.owner.none') : displayName(owner),
    },
    {
      key: 'close',
      term: t('fields.expectedClose'),
      details: deal.expectedCloseDate === undefined ? none : formatDay(locale, deal.expectedCloseDate),
    },
    {
      key: 'tags',
      term: t('fields.tags'),
      details:
        deal.tags.length === 0 ? (
          none
        ) : (
          <span className={styles['flags']}>
            {deal.tags.map((tag) => (
              <Badge key={tag}>{tag}</Badge>
            ))}
          </span>
        ),
    },
    ...(deal.status === 'open'
      ? [{ key: 'flags', term: t('fields.next'), details: <DealFlags deal={deal} /> }]
      : []),
    ...customFieldItems(custom.data ?? [], deal.custom),
  ];
  return (
    <Card>
      <section aria-labelledby={headingId} className={styles['panel']}>
        <h2 id={headingId} className={styles['panelTitle']}>
          {t('page.details')}
        </h2>
        <DescriptionList layout="stacked" items={items} />
      </section>
    </Card>
  );
}
