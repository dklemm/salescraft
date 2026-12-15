// The deals page (`/deals`, docs/proposals/crm-core.md §3.5, docs/SPEC.md R-5.1.13): a pipeline's deals as
// a board or as a list (`?view=list`), with the pipeline picker (`?pipeline=`; the line switcher's first
// pipeline otherwise) and the filters by owner and tags (`?owner=`, `?tag=`), all kept in the address.
// "New deal" adds a deal to the pipeline shown; a workspace without a pipeline is led to create one.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { usePipelines } from '../../api/catalogue';
import type { Me, Schemas } from '../../api/client';
import { useBusinessLines, useMembers } from '../../api/queries';
import { Link, useSearchParams } from '../../app/router';
import { Button, FormField, Select, TextInput } from '../../ui/base';
import { EmptyState, PageHeader } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { displayName, mayConfigure } from '../../ui/people';
import { FALLBACK_CURRENCY } from '../records/money';
import { parseTags } from '../records/updates';
import { useAddressSearch } from '../records/useAddressSearch';
import { ALL_LINES, useSelectedLine } from '../shell/selectedLine';
import type { DealFilters } from './api';
import { BoardView } from './BoardView';
import { DealList } from './DealList';
import styles from './Deals.module.css';
import { NewDeal } from './NewDeal';

const ANYONE = '-';

/** The filters from the address: `?owner=` (a user id) and `?tag=` (comma-separated tags). */
export function filtersFrom(params: URLSearchParams): DealFilters {
  const tags = parseTags(params.get('tag') ?? '');
  return {
    owner: params.get('owner') ?? undefined,
    ...(tags.length > 0 && { tags }),
  };
}

/**
 * The pipeline shown: the one in the address when the reader may see it, else the first of the line the
 * switcher shows (all lines: the first of all), else none.
 */
export function choosePipeline(
  pipelines: readonly Schemas['Pipeline'][],
  wanted: string | null,
  line: string,
): Schemas['Pipeline'] | undefined {
  const asked = pipelines.find((p) => p.id === wanted);
  if (asked !== undefined) return asked;
  return pipelines.find((p) => line === ALL_LINES || p.businessLineId === line) ?? pipelines[0];
}

export function DealsPage({ me }: { me: Me }) {
  const { t } = useTranslation('deals');
  const selected = useSelectedLine();
  const [params, setParams] = useSearchParams();
  const pipelines = usePipelines();
  const lines = useBusinessLines();
  const members = useMembers();
  const filters = filtersFrom(params);
  const list = params.get('view') === 'list';
  const pipeline = choosePipeline(pipelines.data ?? [], params.get('pipeline'), selected.line);
  const line = lines.data?.find((l) => l.id === pipeline?.businessLineId);
  const [creating, setCreating] = useState({ open: false, session: 0 });
  const update = (next: Record<string, string | undefined>) => {
    setParams({ ...Object.fromEntries(params), ...next });
  };

  // The tags box and ?tag= follow each other, as the contact lists' search does.
  const [typed, setTyped] = useAddressSearch('tag');

  const openNew = () => {
    setCreating((c) => ({ open: true, session: c.session + 1 }));
  };
  const newButton =
    pipeline === undefined ? null : (
      <Button variant="primary" onClick={openNew}>
        {t('board.new')}
      </Button>
    );
  const filtered = filters.owner !== undefined || filters.tags !== undefined;
  const lineName = (p: Schemas['Pipeline']) => lines.data?.find((l) => l.id === p.businessLineId)?.name ?? '';
  const visiblePipelines = (pipelines.data ?? []).filter(
    (p) => selected.line === ALL_LINES || p.businessLineId === selected.line || p.id === pipeline?.id,
  );

  return (
    <>
      <PageHeader
        title={t('board.title')}
        description={t('board.description')}
        actions={
          <>
            <span className={styles['views']} role="group" aria-label={t('board.view')}>
              <Button
                variant={list ? 'ghost' : 'secondary'}
                aria-pressed={!list}
                onClick={() => {
                  update({ view: undefined });
                }}
              >
                {t('board.viewBoard')}
              </Button>
              <Button
                variant={list ? 'secondary' : 'ghost'}
                aria-pressed={list}
                onClick={() => {
                  update({ view: 'list' });
                }}
              >
                {t('board.viewList')}
              </Button>
            </span>
            {newButton}
          </>
        }
      />
      {pipelines.isError ? <ErrorMessage error={pipelines.error} /> : null}
      {pipelines.isSuccess && pipeline === undefined ? (
        <EmptyState
          title={t('board.noPipelineTitle')}
          description={mayConfigure(me) ? t('board.noPipelineText') : t('board.noPipelineMember')}
          action={
            mayConfigure(me) ? (
              <Link to="/settings/pipelines" className={styles['link']}>
                {t('board.createPipeline')}
              </Link>
            ) : undefined
          }
        />
      ) : null}
      {pipeline === undefined ? null : (
        <>
          <div className={styles['filters']} role="search" aria-label={t('board.filters')}>
            <FormField label={t('board.pipeline')}>
              <Select
                value={pipeline.id}
                options={visiblePipelines.map((p) => ({
                  value: p.id,
                  label: selected.line === ALL_LINES ? `${lineName(p)} · ${p.name}` : p.name,
                }))}
                onValueChange={(id) => {
                  update({ pipeline: id });
                }}
              />
            </FormField>
            <FormField label={t('board.owner')}>
              <Select
                value={filters.owner ?? ANYONE}
                options={[
                  { value: ANYONE, label: t('board.anyone') },
                  ...(members.data ?? []).map((m) => ({ value: m.userId, label: displayName(m) })),
                ]}
                onValueChange={(owner) => {
                  update({ owner: owner === ANYONE ? undefined : owner });
                }}
              />
            </FormField>
            <FormField label={t('board.tags')} hint={t('board.tagsHint')} className={styles['search']}>
              <TextInput
                type="search"
                autoComplete="off"
                value={typed}
                onChange={(e) => {
                  setTyped(e.target.value);
                }}
              />
            </FormField>
            {filtered ? (
              <Button
                variant="ghost"
                onClick={() => {
                  setTyped('');
                  update({ owner: undefined, tag: undefined });
                }}
              >
                {t('board.clear')}
              </Button>
            ) : null}
          </div>
          {list ? (
            <DealList pipeline={pipeline} filters={filters} />
          ) : (
            <BoardView
              key={pipeline.id}
              pipeline={pipeline}
              filters={filters}
              filtered={filtered}
              me={me}
              onNew={openNew}
            />
          )}
          <NewDeal
            key={`${pipeline.id}-${String(creating.session)}`}
            pipeline={pipeline}
            currency={line?.defaultCurrency ?? FALLBACK_CURRENCY}
            me={me}
            open={creating.open}
            onOpenChange={(open) => {
              setCreating((c) => ({ ...c, open }));
            }}
          />
        </>
      )}
    </>
  );
}
