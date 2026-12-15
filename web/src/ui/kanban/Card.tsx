import { useSortable } from '@dnd-kit/sortable';
import { CSS } from '@dnd-kit/utilities';
import type { FocusEvent, KeyboardEvent, ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { Icon, IconButton } from '../base';
import { cx } from '../base/cx';
import { Menu, MenuItem, MenuLabel, MenuSeparator } from '../overlay';
import styles from './Board.module.css';
import type { MoveIntent } from './move';

/** The id dnd-kit knows a card by: cards, columns and drop zones share its id space. */
export const cardDragId = (cardId: string) => `card:${cardId}`;

/** A column a card can be sent to from its menu. */
export interface Destination {
  readonly id: string;
  readonly title: string;
}

export interface CardProps {
  readonly id: string;
  /** The card's short name, in its menu button's label and in what is announced ("Acme renewal"). */
  readonly label: string;
  readonly children: ReactNode;
  /** Its column and place there, for the menu. */
  readonly columnId: string;
  readonly index: number;
  readonly size: number;
  readonly destinations: readonly Destination[];
  /** Picked up, by keyboard or pointer: shown pressed. */
  readonly lifted: boolean;
  /** The id of the board's keyboard instructions, which describe the card. */
  readonly instructionsId: string;
  readonly reducedMotion: boolean;
  /**
   * Registers the focusable body, so the board can keep the focus on the card as it moves; returns what
   * lets it go when the body leaves.
   */
  readonly bodyRef: (cardId: string, element: HTMLElement) => () => void;
  readonly onKeyDown: (event: KeyboardEvent<HTMLElement>) => void;
  readonly onBlur: (event: FocusEvent<HTMLElement>) => void;
  /** A move chosen from the menu. */
  readonly onMenuMove: (intent: MoveIntent) => void;
  readonly onOpen?: (() => void) | undefined;
  /** The caller's own items at the end of the card's menu (MenuItems). */
  readonly actions?: ReactNode;
}

/**
 * A card on the board: its body is what the pointer drags and the keyboard picks up (a button, named
 * by its content and described by the board's instructions), and its menu button offers the same moves
 * without dragging (WCAG 2.5.7). The content is the caller's and holds no controls of its own.
 */
export function Card({
  id,
  label,
  children,
  columnId,
  index,
  size,
  destinations,
  lifted,
  instructionsId,
  reducedMotion,
  bodyRef,
  onKeyDown,
  onBlur,
  onMenuMove,
  onOpen,
  actions,
}: CardProps) {
  const { t } = useTranslation('common');
  const { setNodeRef, setActivatorNodeRef, listeners, transform, transition, isDragging } = useSortable({
    id: cardDragId(id),
    ...(reducedMotion && { transition: null }),
  });
  const setBody = (element: HTMLElement | null) => {
    // React 19 calls the cleanup below when the body leaves, never this with null.
    if (!element) return undefined;
    setActivatorNodeRef(element);
    const release = bodyRef(id, element);
    return () => {
      setActivatorNodeRef(null);
      release();
    };
  };
  return (
    <li
      ref={setNodeRef}
      className={cx(styles['card'], isDragging && styles['placeholder'], lifted && styles['lifted'])}
      // dnd-kit moves the card while it is dragged through the CSSOM, which the page's style-src does
      // not govern (docs/proposals/design-system.md §2, CSP Level 3).
      style={{ transform: CSS.Translate.toString(transform), transition }}
    >
      <div
        {...listeners}
        ref={setBody}
        role="button"
        tabIndex={0}
        aria-roledescription={t('ui.kanban.card')}
        aria-describedby={instructionsId}
        aria-pressed={lifted}
        className={styles['cardBody']}
        onKeyDown={onKeyDown}
        onBlur={onBlur}
        onClick={onOpen}
      >
        {children}
      </div>
      <div className={styles['cardMenu']}>
        <Menu
          align="end"
          trigger={
            <IconButton
              size="sm"
              label={t('ui.kanban.cardMenu', { card: label })}
              icon={<Icon.Ellipsis size={16} />}
            />
          }
        >
          {onOpen ? (
            <>
              <MenuItem onSelect={onOpen}>{t('ui.kanban.open')}</MenuItem>
              <MenuSeparator />
            </>
          ) : null}
          <MenuLabel>{t('ui.kanban.moveTo')}</MenuLabel>
          {destinations.map((destination) => (
            <MenuItem
              key={destination.id}
              disabled={destination.id === columnId}
              onSelect={() => {
                onMenuMove({ cardId: id, toColumn: destination.id, index: 0 });
              }}
            >
              {destination.title}
            </MenuItem>
          ))}
          <MenuSeparator />
          <MenuItem
            disabled={index === 0}
            onSelect={() => {
              onMenuMove({ cardId: id, toColumn: columnId, index: index - 1 });
            }}
          >
            {t('ui.kanban.moveUp')}
          </MenuItem>
          <MenuItem
            disabled={index >= size - 1}
            onSelect={() => {
              onMenuMove({ cardId: id, toColumn: columnId, index: index + 1 });
            }}
          >
            {t('ui.kanban.moveDown')}
          </MenuItem>
          {actions ? (
            <>
              <MenuSeparator />
              {actions}
            </>
          ) : null}
        </Menu>
      </div>
    </li>
  );
}
