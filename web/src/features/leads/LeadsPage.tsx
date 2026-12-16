// The leads inbox (`/leads`, docs/proposals/inbound.md §3 "Web", docs/SPEC.md R-5.1.18): the leads of the
// line the switcher shows as a table (cards at phone width), in tabs by status with their counts, filtered
// by PQL, owner, source and a search, all kept in the address. Triage by keyboard (`j`/`k` move, Enter
// opens the drawer, `q` qualify, `d` disqualify, `v` convert, `a` assign, `n` add a lead, `/` search),
// each also a button, a row menu entry and a palette command. An empty inbox leads to the first lead.
import { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { Me } from '../../api/client';
import { useBusinessLines, useMembers } from '../../api/queries';
import { Link, useSearchParams } from '../../app/router';
import { hasRoute } from '../../app/routes';
import { useLocale } from '../../i18n/useLocale';
import { Badge, Button, buttonClass, FormField, Select, TextInput } from '../../ui/base';
import { useRegisterCommands, type CommandItem } from '../../ui/command';
import { EmptyState, PageHeader, Tab, TabList, TabPanel, Table, Tabs, type Column } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { useToast } from '../../ui/overlay';
import { displayName, mayConfigure } from '../../ui/people';
import { IMPORT_PATH, importStartPath } from '../import/links';
import { contactPath } from '../contacts/api';
import { RowMenu, useDialog, type RowAction } from '../records/dialogs';
import { useAddressSearch } from '../records/useAddressSearch';
import { ALL_LINES, useSelectedLine } from '../shell/selectedLine';
import { AssignDialog } from './AssignDialog';
import {
  countsOf,
  leadQuery,
  SOURCES,
  TABS,
  useLeadCounts,
  useLeadMove,
  useLeads,
  type Lead,
  type LeadFilters,
  type Tab as LeadTab,
} from './api';
import { ConvertDialog } from './ConvertDialog';
import { DisqualifyDialog } from './DisqualifyDialog';
import { allowed, LeadDrawer, TRIAGE, type LeadActions } from './LeadDrawer';
import styles from './Leads.module.css';
import { statusTone, useLeadErrors, useLeadLabels } from './labels';
import { NewLead } from './NewLead';
import { follow, step } from './triage';

const ANY = '-';

/** Where an empty inbox leads besides "Add lead", once the app has those pages (steps 05 and 10). */
export const INTEGRATIONS_PATH = '/settings/integrations';

/**
 * The filters from the address: `?line=` (a line's id or `all`; absent: the switcher's line), `?status=`
 * (a tab; absent: New), `?pql=1` or `?pql=0`, `?owner=`, `?source=` and `?q=`.
 */
export function filtersFrom(params: URLSearchParams, selectedLine: string): LeadFilters {
  const line = params.get('line') ?? selectedLine;
  const pql = params.get('pql');
  return {
    businessLine: line === ALL_LINES ? undefined : line,
    tab: TABS.find((t) => t === params.get('status')) ?? 'new',
    pql: pql === '1' ? true : pql === '0' ? false : undefined,
    owner: params.get('owner') ?? undefined,
    source: SOURCES.find((s) => s === params.get('source')),
    q: params.get('q') ?? undefined,
  };
}

/** Whether a filter besides the line and the tab narrows the list. */
export function narrowed(f: LeadFilters): boolean {
  return f.pql !== undefined || f.owner !== undefined || f.source !== undefined || (f.q ?? '').trim() !== '';
}

export function LeadsPage({ me }: { me: Me }) {
  const { t } = useTranslation('leads');
  const { locale } = useLocale();
  const labels = useLeadLabels();
  const errors = useLeadErrors();
  const toast = useToast();
  const selected = useSelectedLine();
  const [params, setParams] = useSearchParams();
  const filters = filtersFrom(params, selected.line);
  const list = useLeads(filters);
  const counts = useLeadCounts();
  const lines = useBusinessLines();
  const members = useMembers();
  const [typed, setTyped] = useAddressSearch('q');
  const search = useRef<HTMLInputElement>(null);
  const update = (next: Record<string, string | undefined>) => {
    setParams({ ...Object.fromEntries(params), ...next });
  };

  const rows = useMemo(() => list.data?.pages.flatMap((p) => p.rows) ?? [], [list.data]);
  const ids = useMemo(() => rows.map((r) => r.id), [rows]);
  const tally = countsOf(counts.data ?? [], filters.businessLine ?? ALL_LINES);
  const line = lines.data?.find((l) => l.id === filters.businessLine);

  // The current lead of keyboard triage. A lead that leaves the list hands its place to the one that
  // took it (triage.ts); the focus follows a move by key, and a lead that left took the focus with it.
  // Another list (a tab, a filter or the search changed) hands nothing on: the lead at the same place
  // there is not one the reader chose, so the current lead stays only if that list has it too.
  const [current, setCurrent] = useState<string | null>(null);
  const listKey = JSON.stringify(leadQuery(filters));
  const [before, setBefore] = useState({ ids, listKey });
  const [focus, setFocus] = useState<{ id: string | null; force: boolean }>({ id: null, force: false });
  // The rows shown are this list's only once it has come; until then (keepPreviousData) they are the
  // last list's, or there are none. A move by key meanwhile waits for the list and then starts there,
  // rather than moving through rows about to go (and losing the focus with them) or being dropped.
  // The moves wait for the list they were pressed on only: another list (a tab or a filter changed) or
  // one that failed to come drops them, so they never all run at once on a list they were not meant for.
  const shown = list.data !== undefined && !list.isPlaceholderData;
  const [waiting, setWaiting] = useState<{ listKey: string; moves: readonly number[] }>({
    listKey,
    moves: [],
  });
  let now = current;
  if (before.ids !== ids) {
    setBefore({ ids, listKey });
    now =
      before.listKey === listKey
        ? follow(ids, before.ids, current)
        : current !== null && ids.includes(current)
          ? current
          : null;
    if (now !== current) {
      setCurrent(now);
      setFocus({ id: now, force: false });
    }
  }
  if (waiting.moves.length > 0 && (waiting.listKey !== listKey || list.isError)) {
    setWaiting({ listKey, moves: [] });
  } else if (shown && waiting.moves.length > 0) {
    setWaiting({ listKey, moves: [] });
    const moved = waiting.moves.reduce<string | null>((at, delta) => step(ids, at, delta), now);
    setCurrent(moved);
    setFocus({ id: moved, force: true });
  }
  const titles = useRef(new Map<string, HTMLButtonElement>());
  useEffect(() => {
    if (focus.id === null) return;
    const active = document.activeElement;
    if (focus.force || active === null || active === document.body) titles.current.get(focus.id)?.focus();
  }, [focus]);
  const lead = rows.find((r) => r.id === current) ?? null;

  const drawer = useDialog<Lead>();
  const disqualify = useDialog<Lead>();
  const convert = useDialog<Lead>();
  const assign = useDialog<Lead>();
  const [creating, setCreating] = useState({ open: false, session: 0 });
  const openNew = () => {
    setCreating((c) => ({ open: true, session: c.session + 1 }));
  };

  const qualify = useLeadMove('/v1/commands/lead.qualify');
  const reopen = useLeadMove('/v1/commands/lead.reopen');
  const failed = qualify.error ?? reopen.error;
  const actions: LeadActions = {
    qualify: (l) => {
      drawer.setOpen(false);
      reopen.reset();
      qualify.mutate(
        {
          leadId: l.id,
          patch: { status: 'qualified' },
          call: { body: { leadId: l.id }, version: l.version },
        },
        {
          onSuccess: () => {
            toast.success(t('actions.qualified', { title: l.title }));
          },
        },
      );
    },
    reopen: (l) => {
      drawer.setOpen(false);
      qualify.reset();
      reopen.mutate(
        { leadId: l.id, patch: { status: 'new' }, call: { body: { leadId: l.id }, version: l.version } },
        {
          onSuccess: () => {
            toast.success(t('actions.reopened', { title: l.title }));
          },
        },
      );
    },
    disqualify: (l) => {
      drawer.setOpen(false);
      disqualify.show(l);
    },
    convert: (l) => {
      drawer.setOpen(false);
      convert.show(l);
    },
    assign: (l) => {
      drawer.setOpen(false);
      assign.show(l);
    },
  };

  // What the palette's commands run, as of the last render (the commands change only with the lead).
  // The shortcuts take a new set of commands a render later, so a lead's command still bound once
  // another list made it no longer current does nothing.
  const listFailed = list.isError;
  const latest = useRef({
    actions,
    ids,
    current,
    lead,
    shown,
    listFailed,
    listKey,
    openNew,
    open: drawer.show,
  });
  useEffect(() => {
    latest.current = { actions, ids, current, lead, shown, listFailed, listKey, openNew, open: drawer.show };
  });
  const onCurrent = (id: string, run: (l: Lead) => void) => {
    const now = latest.current.lead;
    if (now?.id === id) run(now);
  };
  const commands = useMemo<CommandItem[]>(() => {
    const general: CommandItem[] = [
      ...(['next', 'previous'] as const).map((id) => ({
        id,
        label: t(`commands.${id}`),
        shortcut: [id === 'next' ? 'j' : 'k'],
        run: () => {
          const delta = id === 'next' ? 1 : -1;
          if (!latest.current.shown) {
            // A list that failed to come has nothing to move through: the press is dropped.
            if (latest.current.listFailed) return;
            const on = latest.current.listKey;
            setWaiting((w) => ({ listKey: on, moves: w.listKey === on ? [...w.moves, delta] : [delta] }));
            return;
          }
          const next = step(latest.current.ids, latest.current.current, delta);
          setCurrent(next);
          setFocus({ id: next, force: true });
        },
      })),
      { id: 'search', label: t('commands.search'), shortcut: ['/'], run: () => search.current?.focus() },
      {
        id: 'new',
        label: t('commands.new'),
        shortcut: ['n'],
        run: () => {
          latest.current.openNew();
        },
      },
    ];
    if (lead === null) return general;
    const can = allowed(lead);
    const title = lead.title;
    return [
      ...general,
      {
        id: 'open',
        label: t('commands.open', { title }),
        run: () => {
          onCurrent(lead.id, latest.current.open);
        },
      },
      ...TRIAGE.filter(({ action }) => can[action]).map(({ action, key }) => ({
        id: action,
        label: t(`commands.${action}`, { title }),
        ...(key !== undefined && { shortcut: [key] }),
        run: () => {
          onCurrent(lead.id, (l) => {
            if (allowed(l)[action]) latest.current.actions[action](l);
          });
        },
      })),
    ];
  }, [t, lead]);
  useRegisterCommands(t('commands.group'), commands);

  const ownerName = (id: string | undefined) => {
    const m = members.data?.find((x) => x.userId === id);
    return m === undefined ? '' : displayName(m);
  };
  const date = new Intl.DateTimeFormat(locale, { dateStyle: 'medium' });
  const columns: Column<Lead>[] = [
    {
      key: 'title',
      header: t('columns.lead'),
      cell: (l) => (
        <span className={styles['titleCell']}>
          <Button
            variant="ghost"
            size="sm"
            className={styles['title']}
            data-current={l.id === current ? '' : undefined}
            ref={(el) => {
              if (el === null) titles.current.delete(l.id);
              else titles.current.set(l.id, el);
            }}
            onFocus={() => {
              setCurrent(l.id);
            }}
            onClick={() => {
              setCurrent(l.id);
              drawer.show(l);
            }}
          >
            {l.title}
          </Button>
          {l.pql ? <Badge tone="accent">{t('pql.badge', { score: l.pqlScore ?? 0 })}</Badge> : null}
        </span>
      ),
    },
    {
      key: 'contact',
      header: t('columns.contact'),
      cell: (l) => (
        <span className={styles['stack']}>
          {l.person === undefined ? null : (
            <Link to={contactPath('person', l.person.id)} className={styles['link']}>
              {l.person.name}
            </Link>
          )}
          {l.organisation === undefined ? null : (
            <Link to={contactPath('organisation', l.organisation.id)} className={styles['link']}>
              {l.organisation.name}
            </Link>
          )}
        </span>
      ),
    },
    { key: 'source', header: t('columns.source'), cell: (l) => labels.source(l.source) },
    {
      key: 'status',
      header: t('columns.status'),
      cell: (l) => <Badge tone={statusTone[l.status]}>{labels.status(l.status)}</Badge>,
    },
    {
      key: 'score',
      header: t('columns.score'),
      numeric: true,
      cell: (l) => (l.score === undefined ? '' : String(l.score)),
    },
    { key: 'owner', header: t('columns.owner'), cell: (l) => ownerName(l.ownerId) },
    { key: 'created', header: t('columns.created'), cell: (l) => date.format(new Date(l.createdAt)) },
  ];
  const rowActions = (l: Lead) => {
    const can = allowed(l);
    const entries: RowAction[] = [
      {
        label: t('actions.open'),
        onSelect: () => {
          drawer.show(l);
        },
      },
      ...TRIAGE.filter(({ action }) => can[action]).map(({ action }) => ({
        label: t(`actions.${action}`),
        onSelect: () => {
          actions[action](l);
        },
      })),
    ];
    return <RowMenu name={l.title} actions={entries} />;
  };

  const addButton = (
    <Button variant="primary" onClick={openNew}>
      {t('new.open')}
    </Button>
  );
  const clear = () => {
    setTyped('');
    update({ pql: undefined, owner: undefined, source: undefined, q: undefined });
  };
  const empty = (() => {
    if (narrowed(filters)) {
      return (
        <EmptyState
          title={t('empty.noMatches')}
          description={t('empty.noMatchesText')}
          action={<Button onClick={clear}>{t('filters.clear')}</Button>}
        />
      );
    }
    if (counts.isSuccess && tally.all === 0) {
      return (
        <EmptyState
          title={line === undefined ? t('empty.none') : t('empty.noneIn', { line: line.name })}
          description={t('empty.noneText')}
          action={
            <span className={styles['emptyActions']}>
              {addButton}
              {hasRoute(IMPORT_PATH) ? (
                <Link to={importStartPath('leads', filters.businessLine)} className={styles['link']}>
                  {t('common:actions.importCsv')}
                </Link>
              ) : null}
              {mayConfigure(me) && hasRoute(INTEGRATIONS_PATH) ? (
                <Link to={INTEGRATIONS_PATH} className={styles['link']}>
                  {t('empty.connect')}
                </Link>
              ) : null}
            </span>
          }
        />
      );
    }
    return <EmptyState title={t(`empty.tab.${filters.tab}`)} description={t('empty.tabText')} />;
  })();

  return (
    <>
      <PageHeader
        title={t('page.title')}
        description={t('page.description')}
        actions={
          <>
            {hasRoute(IMPORT_PATH) ? (
              <Link to={importStartPath('leads', filters.businessLine)} className={buttonClass()}>
                {t('common:actions.importCsv')}
              </Link>
            ) : null}
            {addButton}
          </>
        }
      />
      <Tabs
        value={filters.tab}
        onValueChange={(tab) => {
          update({ status: tab === 'new' ? undefined : tab });
        }}
      >
        <TabList label={t('tabs.label')}>
          {TABS.map((tab: LeadTab) => (
            <Tab key={tab} value={tab} extra={counts.isSuccess ? String(tally[tab]) : undefined}>
              {labels.tab(tab)}
            </Tab>
          ))}
        </TabList>
        <TabPanel value={filters.tab}>
          <div className={styles['filters']} role="search" aria-label={t('filters.label')}>
            <FormField label={t('filters.search')} className={styles['search']}>
              <TextInput
                ref={search}
                type="search"
                autoComplete="off"
                aria-keyshortcuts="/"
                value={typed}
                onChange={(e) => {
                  setTyped(e.target.value);
                }}
              />
            </FormField>
            <FormField label={t('filters.pql')}>
              <Select
                value={filters.pql === undefined ? ANY : filters.pql ? '1' : '0'}
                options={[
                  { value: ANY, label: t('filters.pqlAny') },
                  { value: '1', label: t('filters.pqlOnly') },
                  { value: '0', label: t('filters.pqlNot') },
                ]}
                onValueChange={(pql) => {
                  update({ pql: pql === ANY ? undefined : pql });
                }}
              />
            </FormField>
            <FormField label={t('filters.owner')}>
              <Select
                value={filters.owner ?? ANY}
                options={[
                  { value: ANY, label: t('filters.anyone') },
                  ...(members.data ?? []).map((m) => ({ value: m.userId, label: displayName(m) })),
                ]}
                onValueChange={(owner) => {
                  update({ owner: owner === ANY ? undefined : owner });
                }}
              />
            </FormField>
            <FormField label={t('filters.source')}>
              <Select
                value={filters.source ?? ANY}
                options={[
                  { value: ANY, label: t('filters.anySource') },
                  ...SOURCES.map((s) => ({ value: s, label: labels.source(s) })),
                ]}
                onValueChange={(source) => {
                  update({ source: source === ANY ? undefined : source });
                }}
              />
            </FormField>
            {narrowed(filters) ? (
              <Button variant="ghost" onClick={clear}>
                {t('filters.clear')}
              </Button>
            ) : null}
          </div>
          {list.isError ? <ErrorMessage error={list.error} /> : null}
          {failed === null ? null : <ErrorMessage error={failed} messages={errors} />}
          <Table
            caption={t('page.title')}
            columns={columns}
            rows={rows}
            rowKey={(l) => l.id}
            rowActions={rowActions}
            loading={list.isPending}
            empty={empty}
          />
          {list.hasNextPage ? (
            <div className={styles['more']}>
              <Button
                loading={list.isFetchingNextPage}
                onClick={() => {
                  void list.fetchNextPage();
                }}
              >
                {t('showMore')}
              </Button>
            </div>
          ) : null}
        </TabPanel>
      </Tabs>
      <LeadDrawer
        key={`drawer-${String(drawer.session)}`}
        lead={drawer.target}
        open={drawer.open}
        onOpenChange={drawer.setOpen}
        actions={actions}
      />
      {disqualify.target === null ? null : (
        <DisqualifyDialog
          key={`disqualify-${String(disqualify.session)}`}
          lead={disqualify.target}
          open={disqualify.open}
          onOpenChange={disqualify.setOpen}
        />
      )}
      {convert.target === null ? null : (
        <ConvertDialog
          key={`convert-${String(convert.session)}`}
          lead={convert.target}
          open={convert.open}
          onOpenChange={convert.setOpen}
        />
      )}
      {assign.target === null ? null : (
        <AssignDialog
          key={`assign-${String(assign.session)}`}
          lead={assign.target}
          open={assign.open}
          onOpenChange={assign.setOpen}
        />
      )}
      <NewLead
        key={`new-${String(creating.session)}`}
        me={me}
        line={filters.businessLine ?? ALL_LINES}
        open={creating.open}
        onOpenChange={(open) => {
          setCreating((c) => ({ ...c, open }));
        }}
      />
    </>
  );
}
