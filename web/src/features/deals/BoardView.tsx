// A pipeline's board (docs/proposals/crm-core.md §3.5, docs/SPEC.md R-3.6.3, R-3.6.8, R-5.1.13): a column
// per stage with its count, total and weighted total (one line per currency), its cards in rank order and
// "Show more" for the rest. A card moved by mouse, touch, keyboard or its menu runs deal.move with the
// card's version (If-Match), shown at once; a refusal puts it back, and a version conflict also says so in
// a toast while the board is read again. While a card is dragged, "Won" and "Lost" drop zones appear
// ("Lost" asks for the reason); each card's menu offers both too.
import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import { ApiError, type Me, type Schemas } from '../../api/client';
import { useMembers } from '../../api/queries';
import { useRouter } from '../../app/router';
import { Button } from '../../ui/base';
import { EmptyState } from '../../ui/data';
import { Board as Kanban, useOptimisticMove, type KanbanColumn, type MoveIntent } from '../../ui/kanban';
import { ErrorMessage } from '../../ui/messages';
import { MenuItem, useToast } from '../../ui/overlay';
import { displayName } from '../../ui/people';
import { MoneyValue, useMoneyText } from '../records/CustomFieldValue';
import { dealChanges, dealPath, neighbours, useBoard, type Deal, type DealFilters } from './api';
import { DealCardContent } from './DealCard';
import styles from './Deals.module.css';
import { useDealErrors } from './labels';
import { LostDialog } from './LostDialog';

const WON = 'won';
const LOST = 'lost';

interface BoardViewProps {
  pipeline: Schemas['Pipeline'];
  filters: DealFilters;
  /** Some filter narrows the cards: an empty board then is no reason to add a deal. */
  filtered: boolean;
  me: Me;
  onNew: () => void;
}

/** A column's count and its totals per currency, each with its weighted total. */
function Summary({ column }: { column: Schemas['Column'] }) {
  const { t } = useTranslation('deals');
  return (
    <span className={styles['summary']}>
      <span>{t('board.count', { count: column.count })}</span>
      {column.totals.map((total) => (
        <span key={total.currency} className={styles['total']}>
          <MoneyValue amountMinor={total.valueMinor} currency={total.currency} />
          <Weighted amountMinor={total.weightedValueMinor} currency={total.currency} />
        </span>
      ))}
    </span>
  );
}

/** A column's weighted total: one message that places the amount, so each language orders it. */
function Weighted({ amountMinor, currency }: { amountMinor: number; currency: string }) {
  const { t } = useTranslation('deals');
  const amount = useMoneyText(amountMinor, currency);
  return <span className={styles['weighted']}>{t('board.weighted', { amount: amount.text })}</span>;
}

export function BoardView({ pipeline, filters, filtered, me, onNew }: BoardViewProps) {
  const { t } = useTranslation('deals');
  const { navigate } = useRouter();
  const toast = useToast();
  const errors = useDealErrors();
  const members = useMembers();
  const [more, setMore] = useState<Readonly<Record<string, number>>>({});
  const board = useBoard(pipeline.id, filters, more);
  const moveDeal = useCommand('/v1/commands/deal.move', dealChanges);
  const win = useCommand('/v1/commands/deal.win', dealChanges);
  const [failure, setFailure] = useState<unknown>(null);
  const [losing, setLosing] = useState<{ deal: Deal; session: number } | null>(null);

  const ownerName = (id: string | undefined) => {
    const m = id === undefined ? undefined : members.data?.find((x) => x.userId === id);
    return m === undefined ? undefined : displayName(m);
  };
  const columns = useMemo<KanbanColumn<Deal>[]>(
    () =>
      (board.data?.stages ?? []).map((column) => ({
        id: column.stage.id,
        title: column.stage.name,
        cards: column.deals,
        summary: <Summary column={column} />,
        footer:
          column.nextCursor === undefined ? undefined : (
            <Button
              size="sm"
              variant="ghost"
              fullWidth
              onClick={() => {
                setMore((m) => ({ ...m, [column.stage.id]: (m[column.stage.id] ?? 0) + 1 }));
              }}
            >
              {t('board.showMore', { name: column.stage.name })}
            </Button>
          ),
      })),
    [board.data, t],
  );
  const deals = useMemo(() => new Map(columns.flatMap((c) => c.cards.map((d) => [d.id, d]))), [columns]);

  // The board as shown, pending moves included: a move's neighbour is the card above it there.
  const shown = useRef<readonly KanbanColumn<Deal>[]>(columns);
  const send = async (intent: MoveIntent) => {
    const deal = deals.get(intent.cardId);
    const target = shown.current.find((c) => c.id === intent.toColumn);
    if (deal === undefined || target === undefined) return;
    setFailure(null);
    try {
      await moveDeal.mutateAsync({
        body: {
          dealId: deal.id,
          stageId: intent.toColumn,
          ...neighbours(target.cards, deal.id, intent.index),
        },
        version: deal.version,
      });
    } catch (error) {
      if (error instanceof ApiError && error.code === 'version_conflict') {
        toast.info(t('board.conflict', { title: deal.title }), { description: t('board.conflictText') });
      } else {
        setFailure(error);
      }
      throw error;
    }
  };
  const optimistic = useOptimisticMove<Deal, KanbanColumn<Deal>>(columns, send, {
    version: board.dataUpdatedAt,
  });
  useLayoutEffect(() => {
    shown.current = optimistic.board;
  });

  const markWon = (deal: Deal) => {
    setFailure(null);
    win.mutate(
      { body: { dealId: deal.id }, version: deal.version },
      {
        onSuccess: () => {
          toast.success(t('won.done', { title: deal.title }));
        },
        onError: setFailure,
      },
    );
  };
  const markLost = (deal: Deal) => {
    setLosing((l) => ({ deal, session: (l?.session ?? 0) + 1 }));
  };

  if (board.isPending) return <p className={styles['muted']}>{t('common:loading')}</p>;
  if (board.isError) return <ErrorMessage error={board.error} />;
  const empty = board.data.stages.every((c) => c.count === 0);
  return (
    <>
      {failure === null ? null : <ErrorMessage error={failure} messages={errors} />}
      {empty && !filtered ? (
        <EmptyState
          title={t('board.emptyTitle', { pipeline: pipeline.name })}
          description={t('board.emptyText')}
          action={
            <Button variant="primary" onClick={onNew}>
              {t('board.new')}
            </Button>
          }
        />
      ) : null}
      {empty && filtered ? <p className={styles['muted']}>{t('board.noMatches')}</p> : null}
      <Kanban<Deal>
        label={t('board.label', { pipeline: pipeline.name })}
        columns={optimistic.board}
        cardLabel={(deal) => deal.title}
        renderCard={(deal) => <DealCardContent deal={deal} owner={ownerName(deal.ownerId)} />}
        onMove={optimistic.move}
        onOpen={(deal) => {
          navigate(dealPath(deal.id));
        }}
        cardActions={(deal) => (
          <>
            <MenuItem
              onSelect={() => {
                markWon(deal);
              }}
            >
              {t('won.action')}
            </MenuItem>
            <MenuItem
              tone="danger"
              onSelect={() => {
                markLost(deal);
              }}
            >
              {t('lost.action')}
            </MenuItem>
          </>
        )}
        zones={[
          { id: WON, label: t('won.zone'), tone: 'success' },
          { id: LOST, label: t('lost.zone'), tone: 'danger' },
        ]}
        onDropInZone={(cardId, zone) => {
          const deal = deals.get(cardId);
          if (deal === undefined) return;
          if (zone === WON) markWon(deal);
          else markLost(deal);
        }}
      />
      {losing === null ? null : (
        <LostDialog
          key={losing.session}
          deal={losing.deal}
          me={me}
          open
          onOpenChange={(open) => {
            if (!open) setLosing(null);
          }}
        />
      )}
    </>
  );
}
