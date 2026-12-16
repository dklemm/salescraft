// The prospect lists (`/lists`, docs/SPEC.md R-5.1.21): the lists of the line the switcher shows (`?line=`
// keeps another, `all` every line), each with its channel and its members counted by status, archived
// ones too with "Show archived" (`?archived=1`). "New list" in the header and in the empty state; a
// row's menu opens the list, archives it or brings it back.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import { useAllBusinessLines, useBusinessLines } from '../../api/queries';
import { Link, useSearchParams } from '../../app/router';
import { useLocale } from '../../i18n/useLocale';
import { cx } from '../../ui/base/cx';
import { Badge, Button, Checkbox } from '../../ui/base';
import { EmptyState, PageHeader, Table, type Column } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { useToast } from '../../ui/overlay';
import { LineName, RowMenu } from '../records/dialogs';
import { ALL_LINES, useSelectedLine } from '../shell/selectedLine';
import { countOf, listChanges, listPath, MEMBER_STATUSES, useProspectLists, type ProspectList } from './api';
import { NewListDialog } from './ListDialogs';
import { useListErrors, useListLabels } from './labels';
import styles from './Lists.module.css';

export function ListsPage() {
  const { t } = useTranslation('lists');
  const { locale } = useLocale();
  const labels = useListLabels();
  const errors = useListErrors();
  const toast = useToast();
  const selected = useSelectedLine();
  const [params, setParams] = useSearchParams();
  const lineParam = params.get('line') ?? selected.line;
  const businessLine = lineParam === ALL_LINES ? undefined : lineParam;
  const archived = params.get('archived') === '1';
  const lists = useProspectLists(businessLine, archived);
  const lines = useBusinessLines();
  const allLines = useAllBusinessLines();
  const archive = useCommand('/v1/commands/prospect_list.archive', listChanges);
  const unarchive = useCommand('/v1/commands/prospect_list.unarchive', listChanges);
  const failed = archive.error ?? unarchive.error;
  const [creating, setCreating] = useState({ open: false, session: 0 });
  const openNew = () => {
    setCreating((c) => ({ open: true, session: c.session + 1 }));
  };
  const number = new Intl.NumberFormat(locale);
  const line = lines.data?.find((l) => l.id === businessLine);

  const columns: Column<ProspectList>[] = [
    {
      key: 'name',
      header: t('columns.name'),
      cell: (l) => (
        <span className={styles['stack']}>
          <span className={styles['name']}>
            <Link to={listPath(l.id)} className={styles['link']}>
              {l.name}
            </Link>
            {l.archivedAt === undefined ? null : <Badge tone="warning">{t('archived')}</Badge>}
          </span>
          {l.description === '' ? null : (
            <span className={cx(styles['muted'], styles['data'])}>{l.description}</span>
          )}
        </span>
      ),
    },
    ...(businessLine === undefined
      ? [
          {
            key: 'line',
            header: t('columns.line'),
            cell: (l: ProspectList) =>
              allLines.data === undefined ? null : (
                <LineName line={allLines.data.find((x) => x.id === l.businessLineId)} variant="badge" />
              ),
          },
        ]
      : []),
    { key: 'channel', header: t('columns.channel'), cell: (l) => labels.channel(l.channel) },
    ...MEMBER_STATUSES.map((s) => ({
      key: s,
      header: labels.status(s),
      numeric: true,
      cell: (l: ProspectList) => number.format(countOf(l.counts, s)),
    })),
    {
      key: 'total',
      header: t('columns.total'),
      numeric: true,
      cell: (l) => number.format(l.counts.total),
    },
  ];

  const rowActions = (l: ProspectList) => (
    <RowMenu
      name={l.name}
      actions={[
        l.archivedAt === undefined
          ? {
              label: t('actions.archive'),
              onSelect: () => {
                unarchive.reset();
                archive.mutate(
                  { body: { listId: l.id }, version: l.version },
                  {
                    onSuccess: () => {
                      toast.success(t('actions.archived', { name: l.name }));
                    },
                  },
                );
              },
            }
          : {
              label: t('actions.unarchive'),
              onSelect: () => {
                archive.reset();
                unarchive.mutate(
                  { body: { listId: l.id }, version: l.version },
                  {
                    onSuccess: () => {
                      toast.success(t('actions.unarchived', { name: l.name }));
                    },
                  },
                );
              },
            },
      ]}
    />
  );

  const newButton = (
    <Button variant="primary" onClick={openNew}>
      {t('new.open')}
    </Button>
  );
  return (
    <>
      <PageHeader title={t('page.title')} description={t('page.description')} actions={newButton} />
      <div className={styles['filters']}>
        <Checkbox
          label={t('page.showArchived')}
          checked={archived}
          onCheckedChange={(checked) => {
            setParams({ ...Object.fromEntries(params), archived: checked === true ? '1' : undefined });
          }}
        />
      </div>
      {lists.isError ? <ErrorMessage error={lists.error} /> : null}
      {failed === null ? null : <ErrorMessage error={failed} messages={errors} />}
      <Table
        caption={t('page.title')}
        columns={columns}
        rows={lists.data ?? []}
        rowKey={(l) => l.id}
        rowActions={rowActions}
        loading={lists.isPending}
        empty={
          <EmptyState
            title={line === undefined ? t('empty.none') : t('empty.noneIn', { line: line.name })}
            description={t('empty.text')}
            action={newButton}
          />
        }
      />
      <NewListDialog
        key={creating.session}
        line={lineParam}
        open={creating.open}
        onOpenChange={(open) => {
          setCreating((c) => ({ ...c, open }));
        }}
      />
    </>
  );
}
