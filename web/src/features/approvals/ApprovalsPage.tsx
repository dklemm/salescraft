// The Approvals queue (`/approvals`; docs/proposals/agents.md §3.8, docs/SPEC.md R-5.1.24): the agents'
// proposals of the lines the reader may all work in, pending first and oldest first, each with its agent,
// the command in words, its record, the agent's rationale (quoted, as what it wrote), its age and expiry;
// beside the list, the current proposal's preview (each field as it is and as proposed). Keyboard triage:
// `j`/`k` move, `a` approves, `r` rejects (an optional reason), `x` selects, `Shift+A` approves the
// selection one command at a time, showing its progress and each refusal on its row.
import { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { Me } from '../../api/client';
import { useAllBusinessLines, useBusinessLines } from '../../api/queries';
import { Link, useSearchParams } from '../../app/router';
import { hasRoute } from '../../app/routes';
import { formatInteger } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { Badge, Button, Checkbox, FormField, Icon, Select } from '../../ui/base';
import { useRegisterCommands, type CommandItem } from '../../ui/command';
import { EmptyState, PageHeader, Skeleton } from '../../ui/data';
import { ErrorMessage, useErrorText } from '../../ui/messages';
import { useToast } from '../../ui/overlay';
import { mayConfigure } from '../../ui/people';
import { AGENTS_PATH } from '../agents/api';
import { follow, step } from '../leads/triage';
import {
  approveEach,
  decidable,
  STATUSES,
  useApprove,
  useProposals,
  type ListedProposal,
  type Outcome,
  type ProposalFilters,
  type ProposalStatus,
} from './api';
import styles from './Approvals.module.css';
import { useCommandWords, useDecisionErrors } from './labels';
import { ProposalDetail, ProposalMeta } from './ProposalDetail';
import { RejectDialog } from './RejectDialog';

/** The status filter's "every status" choice; the queue opens on the pending ones. */
const ANY = 'any';
/** The agent, line and command filters' "all" choice. */
const ALL = 'all';

/** The filters `?status=&agent=&line=&command=` hold; the status is pending unless chosen. */
export function filtersOf(params: URLSearchParams): ProposalFilters {
  const status = params.get('status');
  const pick = (name: string) => {
    const value = params.get(name);
    return value === null || value === '' ? undefined : value;
  };
  return {
    status:
      status === ANY
        ? undefined
        : (STATUSES as readonly string[]).includes(status ?? '')
          ? (status as ProposalStatus)
          : 'pending',
    agent: pick('agent'),
    businessLine: pick('line'),
    command: pick('command'),
  };
}

export function ApprovalsPage({ me }: { me: Me }) {
  const { t } = useTranslation('approvals');
  const { locale } = useLocale();
  const toast = useToast();
  const errorText = useErrorText();
  const errors = useDecisionErrors();
  const words = useCommandWords();
  const [params, setParams] = useSearchParams();
  const filters = filtersOf(params);
  const query = useProposals(filters);
  const lines = useBusinessLines();
  const allLines = useAllBusinessLines();
  const approve = useApprove();
  const proposals = useMemo(() => query.data?.pages.flatMap((p) => p.proposals) ?? [], [query.data]);
  const ids = useMemo(() => proposals.map((p) => p.id), [proposals]);

  const [current, setCurrent] = useState<string | null>(null);
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set());
  const [outcomes, setOutcomes] = useState<ReadonlyMap<string, Outcome>>(new Map());
  const [bulk, setBulk] = useState<{ done: number; total: number } | null>(null);
  // The proposals the last run of the selection sent, as they were read when it started: a refused one
  // that has left the list since (someone else decided it, so it is no longer pending) is said in the
  // selection's bar instead of on its row, until cleared (R-5.1.24; review finding web-agents#1).
  const [sent, setSent] = useState<ReadonlyMap<string, ListedProposal>>(new Map());
  // Whether the last approval was of one proposal (its refusal is said above the queue) or of the
  // selection (each refusal is said on its row), so a single refusal is said even after a selection.
  const [single, setSingle] = useState(false);
  const [rejecting, setRejecting] = useState<{ proposal: ListedProposal; session: number } | null>(null);
  const [rejectOpen, setRejectOpen] = useState(false);
  // The clock the ages and expiries are said against: when the page opened, then when each answer came.
  const [opened] = useState(Date.now);
  const now = useMemo(() => new Date(Math.max(opened, query.dataUpdatedAt)), [opened, query.dataUpdatedAt]);

  // The current proposal follows the list: one that left it (decided, so out of "pending") hands its
  // place to the one that took it, so triage carries on where it was (as the leads inbox does).
  const [before, setBefore] = useState<readonly string[]>(ids);
  if (before !== ids) {
    setBefore(ids);
    const next = follow(ids, before, current);
    if (next !== current) setCurrent(next);
    // A selected proposal that left the list (decided, here or elsewhere) is no longer selected.
    const listed = new Set(ids);
    if ([...selected].some((id) => !listed.has(id))) {
      setSelected(new Set([...selected].filter((id) => listed.has(id))));
    }
  }
  const shown = proposals.find((p) => p.id === current) ?? null;
  const rows = useRef(new Map<string, HTMLElement>());

  // Set from the moment an approval is sent until its answer, before the page re-renders: a second `a`
  // pressed meanwhile sends nothing (it would be refused as already decided, by this very person).
  const deciding = useRef(false);
  const approveOne = (p: ListedProposal) => {
    if (deciding.current) return;
    deciding.current = true;
    approve.reset();
    setSingle(true);
    approve.mutate(p.id, {
      onSuccess: () => {
        toast.success(t('approved', { command: words(p.command) }));
      },
      onSettled: () => {
        deciding.current = false;
      },
    });
  };
  const rejectOne = (p: ListedProposal) => {
    setRejecting((r) => ({ proposal: p, session: (r?.session ?? 0) + 1 }));
    setRejectOpen(true);
  };
  const toggle = (id: string) => {
    setSelected((s) => {
      const next = new Set(s);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };
  // The selected proposals that may still be decided, in the list's order: what Shift+A approves and
  // its button counts (one that expired since it was selected stays out).
  const selectedShown = proposals.filter((p) => selected.has(p.id));
  const decidableSelected = selectedShown.filter((p) => decidable(p, now));
  // The refusals of the last run whose proposals are no longer in the list, so have no row to say them on.
  const goneRefusals = [...outcomes].flatMap(([id, o]) => {
    const p = sent.get(id);
    return o.kind === 'failed' && p !== undefined && !ids.includes(id)
      ? [{ proposal: p, error: o.error }]
      : [];
  });
  const busy = approve.isPending || bulk !== null;
  const approveSelected = () => {
    const chosen = decidableSelected.map((p) => p.id);
    if (chosen.length === 0 || busy) return;
    setSingle(false);
    setOutcomes(new Map());
    setSent(new Map(decidableSelected.map((p) => [p.id, p])));
    setBulk({ done: 0, total: chosen.length });
    void approveEach(
      chosen,
      (id) => approve.mutateAsync(id),
      (done, so) => {
        setBulk({ done, total: chosen.length });
        setOutcomes(new Map(so));
      },
    ).then((result) => {
      const approved = [...result.values()].filter((o) => o.kind === 'approved').length;
      setBulk(null);
      // The refused ones stay selected, to try again; those no longer listed are not counted and leave
      // the selection when the list changes (above).
      setSelected(new Set([...result].filter(([, o]) => o.kind === 'failed').map(([id]) => id)));
      if (approved === chosen.length) toast.success(t('bulk.done', { count: approved }));
      else toast.info(t('bulk.partly', { approved, total: chosen.length }));
    });
  };

  const focusRow = (id: string) => {
    rows.current.get(id)?.focus();
  };

  // What the palette's commands and the keys run, as of the last render.
  const latest = useRef({
    ids,
    current,
    shown,
    now,
    busy,
    approveOne,
    rejectOne,
    toggle,
    approveSelected,
    focusRow,
  });
  useEffect(() => {
    latest.current = {
      ids,
      current,
      shown,
      now,
      busy,
      approveOne,
      rejectOne,
      toggle,
      approveSelected,
      focusRow,
    };
  });
  const commands = useMemo<CommandItem[]>(
    () => [
      ...(['next', 'previous'] as const).map((id) => ({
        id,
        label: t(`keys.${id}`),
        shortcut: [id === 'next' ? 'j' : 'k'],
        run: () => {
          const next = step(latest.current.ids, latest.current.current, id === 'next' ? 1 : -1);
          setCurrent(next);
          // The row is on the page already (j and k only move between shown ones).
          if (next !== null) latest.current.focusRow(next);
        },
      })),
      {
        id: 'approve',
        label: t('keys.approve'),
        shortcut: ['a'],
        run: () => {
          const p = latest.current.shown;
          // Not while an approval or the selection's run is under way (as the buttons).
          if (p !== null && !latest.current.busy && decidable(p, latest.current.now))
            latest.current.approveOne(p);
        },
      },
      {
        id: 'reject',
        label: t('keys.reject'),
        shortcut: ['r'],
        run: () => {
          const p = latest.current.shown;
          // Not while an approval or the selection's run is under way (as the buttons).
          if (p !== null && !latest.current.busy && decidable(p, latest.current.now))
            latest.current.rejectOne(p);
        },
      },
      {
        id: 'select',
        label: t('keys.select'),
        shortcut: ['x'],
        run: () => {
          const p = latest.current.shown;
          // Not while an approval or the selection's run is under way (as the buttons).
          if (p !== null && !latest.current.busy && decidable(p, latest.current.now))
            latest.current.toggle(p.id);
        },
      },
      {
        id: 'approveSelected',
        label: t('keys.approveSelected'),
        shortcut: ['A'],
        run: () => {
          latest.current.approveSelected();
        },
      },
    ],
    [t],
  );
  useRegisterCommands(t('keys.group'), commands);

  // The agents and commands the filters offer: those of the proposals read, and the one chosen.
  const agentOptions = new Map(proposals.map((p) => [p.agentId, p.agentName]));
  if (filters.agent !== undefined && !agentOptions.has(filters.agent)) {
    agentOptions.set(filters.agent, t('filters.chosenAgent'));
  }
  const commandOptions = new Set(proposals.map((p) => p.command));
  if (filters.command !== undefined) commandOptions.add(filters.command);
  const setFilter = (name: string, value: string | undefined) => {
    const next: Record<string, string | undefined> = {
      status: params.get('status') ?? undefined,
      agent: params.get('agent') ?? undefined,
      line: params.get('line') ?? undefined,
      command: params.get('command') ?? undefined,
    };
    next[name] = value;
    setSelected(new Set());
    setOutcomes(new Map());
    setParams(next);
  };
  const filtered =
    filters.agent !== undefined ||
    filters.businessLine !== undefined ||
    filters.command !== undefined ||
    filters.status !== 'pending';

  return (
    <>
      <PageHeader title={t('title')} description={t('description')} />
      <div className={styles['filters']} role="group" aria-label={t('filters.label')}>
        <FormField label={t('filters.status')}>
          <Select
            value={filters.status ?? ANY}
            options={[
              ...STATUSES.map((s) => ({ value: s, label: t(`status.${s}`) })),
              { value: ANY, label: t('filters.anyStatus') },
            ]}
            onValueChange={(v) => {
              setFilter('status', v === 'pending' ? undefined : v);
            }}
          />
        </FormField>
        <FormField label={t('filters.agent')}>
          <Select
            value={filters.agent ?? ALL}
            options={[
              { value: ALL, label: t('filters.allAgents') },
              ...[...agentOptions].map(([value, label]) => ({ value, label })),
            ]}
            onValueChange={(v) => {
              setFilter('agent', v === ALL ? undefined : v);
            }}
          />
        </FormField>
        <FormField label={t('filters.line')}>
          <Select
            value={filters.businessLine ?? ALL}
            options={[
              { value: ALL, label: t('filters.allLines') },
              ...(lines.data ?? []).map((l) => ({ value: l.id, label: l.name })),
            ]}
            onValueChange={(v) => {
              setFilter('line', v === ALL ? undefined : v);
            }}
          />
        </FormField>
        <FormField label={t('filters.command')}>
          <Select
            value={filters.command ?? ALL}
            options={[
              { value: ALL, label: t('filters.allCommands') },
              ...[...commandOptions].sort().map((c) => ({ value: c, label: words(c) })),
            ]}
            onValueChange={(v) => {
              setFilter('command', v === ALL ? undefined : v);
            }}
          />
        </FormField>
      </div>
      {selectedShown.length > 0 || bulk !== null || goneRefusals.length > 0 ? (
        <div className={styles['bulk']} role="region" aria-label={t('bulk.label')}>
          {selectedShown.length > 0 || bulk !== null ? (
            <>
              <span>
                {bulk === null
                  ? t('bulk.selected', { count: selectedShown.length })
                  : t('bulk.progress', { done: bulk.done, total: bulk.total })}
              </span>
              <Button
                variant="primary"
                size="sm"
                loading={bulk !== null}
                disabled={decidableSelected.length === 0}
                aria-keyshortcuts="Shift+A"
                onClick={approveSelected}
              >
                {t('bulk.approve', { count: decidableSelected.length })}
              </Button>
            </>
          ) : null}
          {goneRefusals.length > 0 ? (
            <ul className={styles['goneRefusals']}>
              {goneRefusals.map(({ proposal: p, error }) => (
                <li key={p.id}>
                  <strong>{words(p.command)}</strong>{' '}
                  <span className={styles['rowError']} role="alert">
                    {errorText(error, errors)}
                  </span>
                </li>
              ))}
            </ul>
          ) : null}
          <Button
            size="sm"
            variant="ghost"
            disabled={bulk !== null}
            onClick={() => {
              setSelected(new Set());
              setOutcomes(new Map());
            }}
          >
            {t('bulk.clear')}
          </Button>
        </div>
      ) : null}
      {query.isError ? <ErrorMessage error={query.error} /> : null}
      {approve.isError && single ? <ErrorMessage error={approve.error} messages={errors} /> : null}
      {query.isPending ? (
        <div className={styles['loading']} aria-busy="true">
          <Skeleton shape="text" width="full" />
          <Skeleton shape="text" width="threeQuarters" />
          <Skeleton shape="text" width="half" />
        </div>
      ) : query.data !== undefined && proposals.length === 0 ? (
        <EmptyState
          icon={Icon.ListChecks}
          title={filtered ? t('empty.filteredTitle') : t('empty.title')}
          description={filtered ? t('empty.filteredText') : t('empty.text')}
          action={
            !filtered && mayConfigure(me) && hasRoute(AGENTS_PATH) ? (
              <Link to={AGENTS_PATH} className={styles['link']}>
                {t('empty.connect')}
              </Link>
            ) : undefined
          }
        />
      ) : query.data !== undefined ? (
        // Kept on a failed refetch or "Show more": the error is said above, the proposals stay.
        <div className={styles['queue']}>
          <div className={styles['listColumn']}>
            <ul className={styles['list']} aria-label={t('list.label')}>
              {proposals.map((p) => {
                const outcome = outcomes.get(p.id);
                const open = decidable(p, now);
                return (
                  <li key={p.id} className={styles['row']} data-current={p.id === current ? '' : undefined}>
                    {open ? (
                      <Checkbox
                        label={t('list.select', { command: words(p.command), agent: p.agentName })}
                        className={styles['select']}
                        checked={selected.has(p.id)}
                        disabled={bulk !== null}
                        onCheckedChange={() => {
                          toggle(p.id);
                        }}
                      />
                    ) : null}
                    <div className={styles['rowBody']}>
                      <Button
                        variant="ghost"
                        size="sm"
                        className={styles['rowTitle']}
                        aria-current={p.id === current ? 'true' : undefined}
                        ref={(el) => {
                          if (el === null) rows.current.delete(p.id);
                          else rows.current.set(p.id, el);
                        }}
                        onFocus={() => {
                          setCurrent(p.id);
                        }}
                        onClick={() => {
                          setCurrent(p.id);
                        }}
                      >
                        {words(p.command)}
                      </Button>
                      <ProposalMeta proposal={p} now={now} lines={allLines.data ?? []} />
                      {outcome?.kind === 'failed' ? (
                        <p className={styles['rowError']} role="alert">
                          {errorText(outcome.error, errors)}
                        </p>
                      ) : outcome?.kind === 'approved' ? (
                        <p className={styles['rowDone']}>{t('bulk.rowApproved')}</p>
                      ) : null}
                    </div>
                    {open ? (
                      <div className={styles['rowActions']}>
                        <Button
                          size="sm"
                          variant="secondary"
                          disabled={bulk !== null || approve.isPending}
                          onClick={() => {
                            setCurrent(p.id);
                            rejectOne(p);
                          }}
                          aria-label={t('rejectNamed', { command: words(p.command) })}
                        >
                          {t('reject')}
                        </Button>
                        <Button
                          size="sm"
                          variant="primary"
                          disabled={bulk !== null || approve.isPending}
                          onClick={() => {
                            setCurrent(p.id);
                            approveOne(p);
                          }}
                          aria-label={t('approveNamed', { command: words(p.command) })}
                        >
                          {t('approve')}
                        </Button>
                      </div>
                    ) : (
                      <Badge tone={p.status === 'approved' ? 'success' : 'neutral'}>
                        {t(`status.${p.status}`)}
                      </Badge>
                    )}
                  </li>
                );
              })}
            </ul>
            {query.hasNextPage ? (
              <Button
                className={styles['more']}
                loading={query.isFetchingNextPage}
                onClick={() => {
                  void query.fetchNextPage();
                }}
              >
                {t('list.more')}
              </Button>
            ) : null}
            <p className={styles['hint']}>
              {t('list.count', { count: proposals.length, shown: formatInteger(locale, proposals.length) })}
            </p>
          </div>
          <aside className={styles['detail']} aria-label={t('detail.label')}>
            {shown === null ? (
              <p className={styles['hint']}>{t('detail.none')}</p>
            ) : (
              <ProposalDetail
                key={shown.id}
                listed={shown}
                now={now}
                busy={approve.isPending || bulk !== null}
                onApprove={approveOne}
                onReject={rejectOne}
              />
            )}
          </aside>
        </div>
      ) : null}
      {rejecting === null ? null : (
        <RejectDialog
          key={rejecting.session}
          proposal={rejecting.proposal}
          open={rejectOpen}
          onOpenChange={setRejectOpen}
        />
      )}
    </>
  );
}
