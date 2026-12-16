// A prospect list's page (`/lists/:id`, docs/SPEC.md R-5.1.21): its line, channel and description; its
// members in tabs by status (`?status=`) with their counts, 50 at a time with "Show more", each with the
// person's or organisation's name (a link to their page), its status (an exclusion's reason under it) and
// the day it was added. Members are chosen with the checkboxes for a bulk status change or removal; each
// row's menu logs a touch, changes its status or removes it. An archived list says so, offers to bring
// it back and takes no change.
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import { useAllBusinessLines } from '../../api/queries';
import { Link, useSearchParams } from '../../app/router';
import { formatDate } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { cx } from '../../ui/base/cx';
import { Badge, Button } from '../../ui/base';
import { EmptyState, PageHeader, Tab, TabList, TabPanel, Table, Tabs, type Column } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { Confirm, useToast } from '../../ui/overlay';
import { contactPath } from '../contacts/api';
import { DraftsPanel } from '../outreach/Drafts';
import { MemberOutreach } from '../outreach/Eligibility';
import { LineName, RowMenu, useDialog } from '../records/dialogs';
import {
  batches,
  countOf,
  listChanges,
  LISTS_PATH,
  MEMBER_STATUSES,
  memberTarget,
  useListMembers,
  useProspectList,
  type ListMember,
  type MemberStatus,
  type ProspectList,
} from './api';
import { AddMembersDialog, StatusDialog } from './ListDialogs';
import { memberTone, useListErrors, useListLabels } from './labels';
import styles from './Lists.module.css';
import { LogTouchDialog } from './LogTouch';

type ListTab = MemberStatus | 'all';
const TABS: readonly ListTab[] = ['all', ...MEMBER_STATUSES];

/** The tab from the address: `?status=` a member status; absent, every member. */
export function tabFrom(params: URLSearchParams): ListTab {
  return MEMBER_STATUSES.find((s) => s === params.get('status')) ?? 'all';
}

export function ListPage({ id }: { id: string }) {
  const { t } = useTranslation('lists');
  const list = useProspectList(id);
  if (list.isPending) return <p className={styles['muted']}>{t('common:loading')}</p>;
  if (list.isError) return <ErrorMessage error={list.error} />;
  if (list.data === undefined) {
    return (
      <EmptyState
        title={t('page.missing')}
        description={t('page.missingText')}
        action={
          <Link to={LISTS_PATH} className={styles['link']}>
            {t('page.toLists')}
          </Link>
        }
      />
    );
  }
  return <ListBody list={list.data} />;
}

function ListBody({ list }: { list: ProspectList }) {
  const { t } = useTranslation('lists');
  const { locale } = useLocale();
  const labels = useListLabels();
  const errors = useListErrors();
  // A member gone from the list (another reader removed it) in a bulk change: reload, not touch advice.
  const memberErrors = { ...errors, prospect_list_member_not_found: t('errors.memberGone') };
  const number = new Intl.NumberFormat(locale);
  const toast = useToast();
  const lines = useAllBusinessLines();
  const [params, setParams] = useSearchParams();
  const tab = tabFrom(params);
  const members = useListMembers(list.id, tab === 'all' ? undefined : tab);
  const rows = members.data?.pages.flatMap((p) => p.rows) ?? [];
  const archived = list.archivedAt !== undefined;
  const [chosen, setChosen] = useState<Set<string>>(new Set());
  // Only members shown can be chosen: another tab, or a member gone from this one, leaves the choice.
  const selected = new Set(rows.filter((m) => chosen.has(m.id)).map((m) => m.id));
  const add = useDialog<null>();
  const touch = useDialog<ListMember>();
  const status = useDialog<string[]>();
  const [removing, setRemoving] = useState<string[] | null>(null);
  // The members removed so far in this confirmation, a retry's included: what its toast counts.
  const removed = useRef(0);
  const remove = useCommand('/v1/commands/prospect_list.remove_members', listChanges);
  const unarchive = useCommand('/v1/commands/prospect_list.unarchive', listChanges);
  const nameOf = (m: ListMember) => m.name ?? t('common:records.unknownRecord');

  const columns: Column<ListMember>[] = [
    {
      key: 'name',
      header: t('members.name'),
      cell: (m) => {
        const who = memberTarget(m);
        return (
          <span className={styles['name']}>
            <Link to={contactPath(who.kind, who.id)} className={cx(styles['link'], styles['data'])}>
              {nameOf(m)}
            </Link>
            {m.deleted === true ? <Badge tone="warning">{t('members.deleted')}</Badge> : null}
          </span>
        );
      },
    },
    { key: 'kind', header: t('members.kind'), cell: (m) => t(`kind.${memberTarget(m).kind}`) },
    {
      key: 'status',
      header: t('members.status'),
      cell: (m) => (
        <span className={styles['stack']}>
          <span>
            <Badge tone={memberTone[m.status]}>{labels.status(m.status)}</Badge>
          </span>
          {m.excludedReason === undefined ? null : (
            <span className={cx(styles['muted'], styles['data'])}>{m.excludedReason}</span>
          )}
        </span>
      ),
    },
    {
      key: 'outreach',
      header: t('outreach:eligibility.column'),
      cell: (m) => <MemberOutreach eligibility={m.outreach} />,
    },
    { key: 'added', header: t('members.added'), cell: (m) => formatDate(locale, m.addedAt) },
  ];

  const rowActions = (m: ListMember) => (
    <RowMenu
      name={nameOf(m)}
      actions={[
        {
          label: t('touch.open'),
          disabled: archived || m.deleted === true,
          onSelect: () => {
            touch.show(m);
          },
        },
        {
          label: t('members.changeStatus'),
          disabled: archived,
          onSelect: () => {
            status.show([m.id]);
          },
        },
        {
          label: t('members.remove'),
          disabled: archived,
          onSelect: () => {
            remove.reset();
            setRemoving([m.id]);
          },
        },
      ]}
    />
  );

  const line = lines.data?.find((l) => l.id === list.businessLineId);
  return (
    <>
      <PageHeader
        title={list.name}
        description={list.description === '' ? undefined : list.description}
        actions={
          archived ? undefined : (
            <Button
              variant="primary"
              onClick={() => {
                add.show(null);
              }}
            >
              {t('add.open')}
            </Button>
          )
        }
      />
      <p className={styles['muted']}>
        {lines.data === undefined ? null : <LineName line={line} />} ·{' '}
        {t('page.workedOn', { channel: labels.channel(list.channel) })}
      </p>
      {archived ? (
        <div className={styles['banner']} role="status">
          <span>{t('page.archivedText')}</span>
          <Button
            variant="primary"
            loading={unarchive.isPending}
            onClick={() => {
              unarchive.mutate(
                { body: { listId: list.id }, version: list.version },
                {
                  onSuccess: () => {
                    toast.success(t('actions.unarchived', { name: list.name }));
                  },
                },
              );
            }}
          >
            {t('actions.unarchive')}
          </Button>
          {unarchive.error === null ? null : <ErrorMessage error={unarchive.error} messages={errors} />}
        </div>
      ) : null}
      <DraftsPanel filter={{ list: list.id }} readOnly={archived} />
      <Tabs
        value={tab}
        onValueChange={(next) => {
          setParams({ ...Object.fromEntries(params), status: next === 'all' ? undefined : next });
        }}
      >
        <TabList label={t('members.tabs')}>
          {TABS.map((s) => (
            <Tab key={s} value={s} extra={number.format(countOf(list.counts, s))}>
              {s === 'all' ? t('members.all') : labels.status(s)}
            </Tab>
          ))}
        </TabList>
        <TabPanel value={tab}>
          {selected.size === 0 || archived ? null : (
            <div className={styles['bulk']} role="group" aria-label={t('bulk.label')}>
              <span className={styles['bulkCount']}>{t('bulk.chosen', { count: selected.size })}</span>
              <Button
                onClick={() => {
                  status.show([...selected]);
                }}
              >
                {t('members.changeStatus')}
              </Button>
              <Button
                variant="danger"
                onClick={() => {
                  remove.reset();
                  setRemoving([...selected]);
                }}
              >
                {t('members.remove')}
              </Button>
            </div>
          )}
          {members.isError ? <ErrorMessage error={members.error} messages={errors} /> : null}
          <Table
            caption={t('members.caption', { name: list.name })}
            columns={columns}
            rows={rows}
            rowKey={(m) => m.id}
            rowActions={rowActions}
            selection={archived ? undefined : { selected, onChange: setChosen, rowLabel: nameOf }}
            loading={members.isPending}
            empty={
              tab === 'all' ? (
                <EmptyState
                  title={t('members.empty')}
                  description={archived ? undefined : t('members.emptyText')}
                />
              ) : (
                <EmptyState title={t('members.emptyTab', { status: labels.status(tab) })} />
              )
            }
          />
          {members.hasNextPage ? (
            <div className={styles['more']}>
              <Button
                loading={members.isFetchingNextPage}
                onClick={() => {
                  void members.fetchNextPage();
                }}
              >
                {t('members.more')}
              </Button>
            </div>
          ) : null}
        </TabPanel>
      </Tabs>
      {add.session === 0 ? null : (
        <AddMembersDialog key={add.session} list={list} open={add.open} onOpenChange={add.setOpen} />
      )}
      {touch.target === null ? null : (
        <LogTouchDialog
          key={touch.session}
          target={{ ...memberTarget(touch.target), name: nameOf(touch.target) }}
          list={list}
          open={touch.open}
          onOpenChange={touch.setOpen}
        />
      )}
      {status.target === null ? null : (
        <StatusDialog
          key={status.session}
          list={list}
          memberIds={status.target}
          open={status.open}
          onOpenChange={status.setOpen}
          onDone={() => {
            setChosen(new Set());
          }}
        />
      )}
      <Confirm
        open={removing !== null}
        onOpenChange={(open) => {
          if (open) return;
          setRemoving(null);
          removed.current = 0;
        }}
        title={t('remove.title', { count: removing?.length ?? 0, name: list.name })}
        description={t('remove.text')}
        confirmLabel={t('remove.confirm')}
        onConfirm={async () => {
          // Each batch removed is taken off what is left, so a retry after a refusal sends only the
          // members still on the list (R-3.11.3 names members of the list).
          let left = removing ?? [];
          for (const batch of batches(left)) {
            await remove.mutateAsync({ body: { listId: list.id, memberIds: batch } });
            removed.current += batch.length;
            left = left.slice(batch.length);
            if (left.length > 0) setRemoving(left);
          }
          toast.success(t('remove.done', { count: removed.current }));
          setChosen(new Set());
        }}
      >
        {remove.error === null ? null : <ErrorMessage error={remove.error} messages={memberErrors} />}
      </Confirm>
    </>
  );
}
