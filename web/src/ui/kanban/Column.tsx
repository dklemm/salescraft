import { useDroppable } from '@dnd-kit/core';
import { SortableContext, type SortingStrategy } from '@dnd-kit/sortable';
import { useId, type ReactNode } from 'react';

import styles from './Board.module.css';

/** The id dnd-kit knows a column's list by (for drops on an empty column or below its cards). */
export const columnDragId = (columnId: string) => `column:${columnId}`;

/**
 * Displaces no card. The board moves the dragged card in its own model while it is dragged (move.ts
 * decides where), so the cards and the placeholder already stand where the drop will land; a sortable
 * strategy would shift them again by the card under the pointer and show a different place.
 */
const inPlace: SortingStrategy = () => null;

export interface ColumnProps {
  readonly id: string;
  readonly title: string;
  /** The header's slot beside the title: counts, totals and weighted totals, filled by the caller. */
  readonly summary?: ReactNode;
  /** Below the cards: "Show more", an add button; the caller's. */
  readonly footer?: ReactNode;
  /** The dnd-kit ids of its cards, in order. */
  readonly items: readonly string[];
  /** Its Cards. */
  readonly children: ReactNode;
}

/** A column of the board: a named section with a header (title and summary) and its list of cards. */
export function Column({ id, title, summary, footer, items, children }: ColumnProps) {
  const headingId = useId();
  const { setNodeRef, isOver } = useDroppable({ id: columnDragId(id) });
  return (
    <section className={styles['column']} aria-labelledby={headingId} data-over={isOver || undefined}>
      <header className={styles['columnHeader']}>
        <h2 id={headingId} className={styles['columnTitle']}>
          {title}
        </h2>
        {summary === undefined ? null : <div className={styles['summary']}>{summary}</div>}
      </header>
      <SortableContext id={id} items={[...items]} strategy={inPlace}>
        <ul ref={setNodeRef} className={styles['cards']}>
          {children}
        </ul>
      </SortableContext>
      {footer === undefined ? null : <div className={styles['columnFooter']}>{footer}</div>}
    </section>
  );
}
