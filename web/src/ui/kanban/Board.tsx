import {
  closestCorners,
  DndContext,
  DragOverlay,
  MouseSensor,
  pointerWithin,
  TouchSensor,
  useDroppable,
  useSensor,
  useSensors,
  type Announcements,
  type CollisionDetection,
  type DragEndEvent,
  type DragOverEvent,
  type DragStartEvent,
  type UniqueIdentifier,
} from '@dnd-kit/core';
import {
  useCallback,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type FocusEvent,
  type KeyboardEvent,
  type ReactNode,
} from 'react';
import { useTranslation } from 'react-i18next';

import a11y from '../base/a11y.module.css';
import { cx } from '../base/cx';
import styles from './Board.module.css';
import { Card, cardDragId } from './Card';
import { Column } from './Column';
import { track } from './elements';
import {
  dropTarget,
  locate,
  move,
  samePlace,
  stay,
  step,
  type BoardCard,
  type BoardColumn,
  type MoveIntent,
  type Step,
} from './move';

/** A column as the board shows it: its cards, its title, and the caller's summary and footer. */
export interface KanbanColumn<C extends BoardCard> extends BoardColumn<C> {
  readonly title: string;
  /** Beside the title: counts, totals and weighted totals. */
  readonly summary?: ReactNode;
  /** Below the cards. */
  readonly footer?: ReactNode;
}

/** A place to drop a card on that is not a column ("Won", "Lost"), shown while a card is dragged. */
export interface DropZone {
  readonly id: string;
  readonly label: string;
  readonly tone?: 'neutral' | 'success' | 'danger';
}

export interface BoardProps<C extends BoardCard> {
  /** The board's name for screen readers (the pipeline's). */
  label: string;
  columns: readonly KanbanColumn<C>[];
  /** A card's short name, for its menu button and for what is announced. */
  cardLabel: (card: C) => string;
  /** A card's content: text, badges, avatars; no controls (the card itself is the button). */
  renderCard: (card: C) => ReactNode;
  /**
   * Asked to move a card; the board never moves one itself. A promise that rejects tells the board the
   * move failed, and it says so (useOptimisticMove's `move` puts the card back and rejects).
   */
  onMove: (intent: MoveIntent) => Promise<unknown> | undefined;
  /** A click on a card (not a drag), and the first item of its menu. */
  onOpen?: (card: C) => void;
  /** The caller's own items at the end of each card's menu (MenuItems). */
  cardActions?: (card: C) => ReactNode;
  /** Drop zones shown while a card is dragged with the pointer. */
  zones?: readonly DropZone[];
  /** A card dropped on a zone. */
  onDropInZone?: (cardId: string, zoneId: string) => void;
  className?: string;
}

/** A card picked up: where it was and where it would go. */
interface Lift {
  readonly mode: 'keyboard' | 'pointer';
  readonly origin: MoveIntent;
  readonly intent: MoveIntent;
}

const keySteps: Readonly<Record<string, Step>> = {
  ArrowUp: 'up',
  ArrowDown: 'down',
  ArrowLeft: 'left',
  ArrowRight: 'right',
};

const zoneDragId = (zoneId: string) => `zone:${zoneId}`;

/** What a dnd-kit id names: a card, a column's list or a drop zone. */
function target(
  id: UniqueIdentifier | undefined,
): { card: string } | { column: string } | { zone: string } | undefined {
  const value = String(id ?? '');
  const colon = value.indexOf(':');
  const kind = value.slice(0, colon);
  const rest = value.slice(colon + 1);
  if (kind === 'card') return { card: rest };
  if (kind === 'column') return { column: rest };
  if (kind === 'zone') return { zone: rest };
  return undefined;
}

const isZone = (id: UniqueIdentifier) => String(id).startsWith('zone:');

/** Zones win when the pointer is inside one; otherwise the card or column nearest the dragged card. */
const collisions: CollisionDetection = (args) => {
  const zones = pointerWithin({
    ...args,
    droppableContainers: args.droppableContainers.filter((container) => isZone(container.id)),
  });
  if (zones.length > 0) return zones;
  return closestCorners({
    ...args,
    droppableContainers: args.droppableContainers.filter((container) => !isZone(container.id)),
  });
};

/** dnd-kit announces nothing itself: the board announces pointer and keyboard moves in its own words. */
const silent: Announcements = {
  onDragStart: () => undefined,
  onDragOver: () => undefined,
  onDragEnd: () => undefined,
  onDragCancel: () => undefined,
};

function prefersReducedMotion(): boolean {
  return (
    typeof window.matchMedia === 'function' && window.matchMedia('(prefers-reduced-motion: reduce)').matches
  );
}

/**
 * A kanban board (docs/proposals/design-system.md §3.2): columns of cards moved with the pointer (drag,
 * or a long press on touch), the keyboard (Space or Enter picks a card up, the arrows move it through
 * the board's model, Space or Enter drops it, Escape puts it back, each step announced) or each card's
 * menu. It shows what it is given and asks `onMove` for every move.
 */
export function Board<C extends BoardCard>({
  label,
  columns,
  cardLabel,
  renderCard,
  onMove,
  onOpen,
  cardActions,
  zones = [],
  onDropInZone,
  className,
}: BoardProps<C>) {
  const { t } = useTranslation('common');
  const instructionsId = useId();
  const [lift, setLift] = useState<Lift | null>(null);
  const [announcement, setAnnouncement] = useState('');
  const bodies = useRef(new Map<string, HTMLElement>());
  const focusCard = useRef<string | null>(null);
  const registerBody = useCallback(
    (cardId: string, element: HTMLElement) => track(bodies.current, cardId, element),
    [],
  );
  const reducedMotion = prefersReducedMotion();

  const shown = useMemo(
    () => (lift ? move<C, KanbanColumn<C>>(columns, lift.intent) : columns),
    [columns, lift],
  );
  const cards = useMemo(
    () => new Map(columns.flatMap((col) => col.cards.map((card) => [card.id, card]))),
    [columns],
  );
  const nameOf = useCallback(
    (cardId: string) => {
      const card = cards.get(cardId);
      return card ? cardLabel(card) : cardId;
    },
    [cards, cardLabel],
  );

  /** Where a card is, as words: its column's title and its position there. */
  const placeOf = useCallback(
    (board: readonly KanbanColumn<C>[], cardId: string) => {
      const at = locate(board, cardId);
      return {
        card: nameOf(cardId),
        column: at ? (board[at.column]?.title ?? '') : '',
        position: (at?.index ?? 0) + 1,
        total: at?.size ?? 0,
      };
    },
    [nameOf],
  );

  // The card being moved by keyboard or from its menu keeps the focus, even when moving it to another
  // column mounts it afresh there.
  useLayoutEffect(() => {
    const id = focusCard.current;
    if (id === null) return;
    const body = bodies.current.get(id);
    if (body && body !== document.activeElement) body.focus();
    if (lift?.mode !== 'keyboard') focusCard.current = null;
  });

  /** Asks for a move away from where the card was; says so when it fails. */
  const commit = useCallback(
    (intent: MoveIntent, origin: MoveIntent) => {
      if (samePlace(intent, origin)) return;
      const back = placeOf(columns, intent.cardId);
      void Promise.resolve(onMove(intent)).catch(() => {
        if (document.activeElement === bodies.current.get(intent.cardId)) focusCard.current = intent.cardId;
        setAnnouncement(t('ui.kanban.failed', { card: back.card, column: back.column }));
      });
    },
    [columns, onMove, placeOf, t],
  );

  const cancel = useCallback(() => {
    if (!lift) return;
    setLift(null);
    setAnnouncement(t('ui.kanban.cancelled', placeOf(columns, lift.origin.cardId)));
  }, [columns, lift, placeOf, t]);

  // A press anywhere puts a card picked up by keyboard back where it was.
  useEffect(() => {
    if (lift?.mode !== 'keyboard') return undefined;
    document.addEventListener('pointerdown', cancel);
    return () => {
      document.removeEventListener('pointerdown', cancel);
    };
  }, [lift, cancel]);

  const onCardKeyDown = (cardId: string) => (event: KeyboardEvent<HTMLElement>) => {
    const key = event.key;
    const mine = lift?.mode === 'keyboard' && lift.intent.cardId === cardId ? lift : null;
    if (!mine) {
      if ((key === ' ' || key === 'Enter') && !event.repeat && !lift) {
        event.preventDefault();
        const at = locate(columns, cardId);
        if (!at) return;
        const origin = stay(at, cardId);
        setLift({ mode: 'keyboard', origin, intent: origin });
        focusCard.current = cardId;
        setAnnouncement(t('ui.kanban.pickedUp', placeOf(columns, cardId)));
      }
      return;
    }
    const direction = keySteps[key];
    if (direction) {
      event.preventDefault();
      const intent = step(shown, cardId, direction);
      if (!intent) return;
      setLift({ ...mine, intent });
      setAnnouncement(t('ui.kanban.moved', placeOf(move(columns, intent), cardId)));
    } else if (key === ' ' || key === 'Enter') {
      event.preventDefault();
      if (event.repeat) return;
      setLift(null);
      focusCard.current = cardId;
      setAnnouncement(t('ui.kanban.dropped', placeOf(move(columns, mine.intent), cardId)));
      commit(mine.intent, mine.origin);
    } else if (key === 'Escape') {
      event.preventDefault();
      focusCard.current = cardId;
      cancel();
    } else if (key === 'Tab') {
      cancel();
    }
  };

  // Focus leaving for another element puts the card back; a card mounted afresh in another column
  // loses the focus to nothing for a moment, which does not.
  const onCardBlur = (cardId: string) => (event: FocusEvent<HTMLElement>) => {
    if (
      lift?.mode === 'keyboard' &&
      lift.intent.cardId === cardId &&
      event.relatedTarget instanceof Element
    ) {
      focusCard.current = null;
      cancel();
    }
  };

  const onMenuMove = (intent: MoveIntent) => {
    const at = locate(columns, intent.cardId);
    if (!at) return;
    focusCard.current = intent.cardId;
    setAnnouncement(t('ui.kanban.dropped', placeOf(move(columns, intent), intent.cardId)));
    commit(intent, stay(at, intent.cardId));
  };

  const sensors = useSensors(
    useSensor(MouseSensor, { activationConstraint: { distance: 4 } }),
    useSensor(TouchSensor, { activationConstraint: { delay: 250, tolerance: 6 } }),
  );

  const onDragStart = ({ active }: DragStartEvent) => {
    const dragged = target(active.id);
    const at = dragged && 'card' in dragged ? locate(columns, dragged.card) : undefined;
    if (!dragged || !('card' in dragged) || !at) return;
    const origin = stay(at, dragged.card);
    setLift({ mode: 'pointer', origin, intent: origin });
    setAnnouncement(t('ui.kanban.pickedUp', placeOf(columns, dragged.card)));
  };

  /** Where the pointer would drop the card now, or undefined over nothing or a zone. */
  const pointerIntent = (activeId: UniqueIdentifier, overId: UniqueIdentifier | undefined) => {
    const card = target(activeId);
    const over = target(overId);
    if (!card || !('card' in card) || !over || 'zone' in over) return undefined;
    return dropTarget(shown, card.card, over);
  };

  const onDragOver = ({ active, over }: DragOverEvent) => {
    const intent = pointerIntent(active.id, over?.id);
    if (lift?.mode === 'pointer' && intent && !samePlace(intent, lift.intent)) setLift({ ...lift, intent });
  };

  const onDragEnd = ({ active, over }: DragEndEvent) => {
    if (lift?.mode !== 'pointer') return;
    setLift(null);
    const cardId = lift.origin.cardId;
    const place = target(over?.id);
    if (place && 'zone' in place) {
      const zone = zones.find((one) => one.id === place.zone);
      if (zone) {
        setAnnouncement(t('ui.kanban.droppedOn', { card: nameOf(cardId), zone: zone.label }));
        onDropInZone?.(cardId, zone.id);
      }
      return;
    }
    const intent = pointerIntent(active.id, over?.id) ?? lift.intent;
    setAnnouncement(t('ui.kanban.dropped', placeOf(move(columns, intent), cardId)));
    commit(intent, lift.origin);
  };

  const onDragCancel = () => {
    cancel();
  };

  const destinations = useMemo(() => columns.map(({ id, title }) => ({ id, title })), [columns]);
  const dragged = lift?.mode === 'pointer' ? cards.get(lift.origin.cardId) : undefined;

  return (
    <section aria-label={label} className={cx(styles['board'], className)}>
      <DndContext
        sensors={sensors}
        collisionDetection={collisions}
        // dnd-kit's own live region (silent) and instructions (empty) stay out of the board, whose
        // one live region says everything.
        accessibility={{
          announcements: silent,
          screenReaderInstructions: { draggable: '' },
          container: document.body,
        }}
        onDragStart={onDragStart}
        onDragOver={onDragOver}
        onDragEnd={onDragEnd}
        onDragCancel={onDragCancel}
      >
        <div className={styles['columns']}>
          {shown.map((column) => (
            <Column
              key={column.id}
              id={column.id}
              title={column.title}
              summary={column.summary}
              footer={column.footer}
              items={column.cards.map((card) => cardDragId(card.id))}
            >
              {column.cards.map((card, index) => (
                <Card
                  key={card.id}
                  id={card.id}
                  label={cardLabel(card)}
                  columnId={column.id}
                  index={index}
                  size={column.cards.length}
                  destinations={destinations}
                  lifted={lift?.intent.cardId === card.id}
                  instructionsId={instructionsId}
                  reducedMotion={reducedMotion}
                  bodyRef={registerBody}
                  onKeyDown={onCardKeyDown(card.id)}
                  onBlur={onCardBlur(card.id)}
                  onMenuMove={onMenuMove}
                  onOpen={
                    onOpen &&
                    (() => {
                      onOpen(card);
                    })
                  }
                  actions={cardActions?.(card)}
                >
                  {renderCard(card)}
                </Card>
              ))}
            </Column>
          ))}
        </div>
        {lift?.mode === 'pointer' && zones.length > 0 ? (
          <div className={styles['zones']}>
            {zones.map((zone) => (
              <Zone key={zone.id} zone={zone} />
            ))}
          </div>
        ) : null}
        <DragOverlay {...(reducedMotion && { dropAnimation: null })}>
          {dragged ? (
            <div className={cx(styles['cardBody'], styles['overlay'])}>{renderCard(dragged)}</div>
          ) : null}
        </DragOverlay>
      </DndContext>
      <p id={instructionsId} className={a11y['visuallyHidden']}>
        {t('ui.kanban.instructions')}
      </p>
      <div role="status" aria-live="polite" aria-atomic="true" className={a11y['visuallyHidden']}>
        {announcement}
      </div>
    </section>
  );
}

function Zone({ zone }: { zone: DropZone }) {
  const { setNodeRef, isOver } = useDroppable({ id: zoneDragId(zone.id) });
  return (
    <div
      ref={setNodeRef}
      className={cx(styles['zone'], styles[zone.tone ?? 'neutral'], isOver && styles['zoneOver'])}
    >
      {zone.label}
    </div>
  );
}
