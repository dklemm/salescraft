import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import a11y from '../base/a11y.module.css';
import { Checkbox, type CheckedState } from '../base/Checkbox';
import { cx } from '../base/cx';
import { ChevronDown, ChevronUp } from '../base/Icon';
import { Skeleton } from './Skeleton';
import styles from './Table.module.css';

export type SortDirection = 'ascending' | 'descending';

/** Which column the rows are sorted by, and which way. The caller sorts; the table only shows it. */
export interface TableSort {
  column: string;
  direction: SortDirection;
}

export interface Column<Row> {
  /** Unique within the table; what TableSort names. */
  key: string;
  /** The column's heading, and each cell's label when rows stack into cards at phone width. */
  header: string;
  /** The cell's content for a row. */
  cell: (row: Row) => ReactNode;
  /** The heading becomes a button that asks for this column's sort (onSortChange). */
  sortable?: boolean;
  /** Numbers and money: aligned to the end, tabular figures. */
  numeric?: boolean;
}

/** Rows chosen with the checkboxes, by key. The caller holds the set; the table asks to change it. */
export interface TableSelection<Row> {
  selected: ReadonlySet<string>;
  onChange: (next: Set<string>) => void;
  /** Names the row in its checkbox's label ("Select Ana Lima"). */
  rowLabel: (row: Row) => string;
}

export interface TableProps<Row> {
  /** The table's name for screen readers (its <caption>, visually hidden: the page's heading shows it). */
  caption: string;
  columns: readonly Column<Row>[];
  rows: readonly Row[];
  /** A stable, unique key per row (its id). */
  rowKey: (row: Row) => string;
  sort?: TableSort | undefined;
  /** Asked when a sortable heading is pressed: that column ascending, or the other way if it is sorted. */
  onSortChange?: (sort: TableSort) => void;
  /** The row's actions at its end (a Menu, an IconButton), named by the row in their labels. */
  rowActions?: (row: Row) => ReactNode;
  selection?: TableSelection<Row> | undefined;
  /** Loading: placeholder rows in place of the rows, the table busy and "Loading…" announced. */
  loading?: boolean;
  /** How many placeholder rows while loading; 5 by default. */
  skeletonRows?: number;
  /** Shown across the table when it has no rows and is not loading (an EmptyState). */
  empty?: ReactNode;
  className?: string | undefined;
}

const skeletonWidths = ['threeQuarters', 'half', 'full', 'quarter'] as const;

/** The sort a press on a column's heading asks for. */
export function nextSort(current: TableSort | undefined, column: string): TableSort {
  if (current?.column === column) {
    return { column, direction: current.direction === 'ascending' ? 'descending' : 'ascending' };
  }
  return { column, direction: 'ascending' };
}

/** The header checkbox's state: every row on the table chosen, some, or none. */
export function headerState(keys: readonly string[], selected: ReadonlySet<string>): CheckedState {
  const chosen = keys.filter((key) => selected.has(key)).length;
  if (chosen === 0) {
    return false;
  }
  return chosen === keys.length ? true : 'indeterminate';
}

/**
 * The selection after a press on the header checkbox: with every row chosen, the table's rows leave it;
 * otherwise they all join it. Keys of rows not on the table (another page) are kept either way.
 */
export function toggleAll(keys: readonly string[], selected: ReadonlySet<string>): Set<string> {
  const next = new Set(selected);
  if (headerState(keys, selected) === true) {
    keys.forEach((key) => next.delete(key));
  } else {
    keys.forEach((key) => next.add(key));
  }
  return next;
}

/* eslint-disable jsx-a11y/no-redundant-roles, jsx-a11y/no-interactive-element-to-noninteractive-role -- the
   table's roles are set explicitly on purpose: WebKit drops the implicit ones when the stacked cards give
   the elements a non-table display (Adrian Roselli, "Tables, CSS Display Properties, and ARIA"). */
/**
 * Rows of records (a semantic <table>): the header stays in view while the page scrolls; sortable
 * headings show the sort and ask for another; rows can be chosen with checkboxes and carry actions at
 * their end; placeholder rows while loading. Below 40 rem each row stacks into a card: the first
 * column as its title, every other value under its column's name. Every element carries its table
 * role explicitly: WebKit drops the implicit ones once the stacked layout gives the elements a
 * non-table display, and the header would no longer name the cells for screen readers.
 */
export function Table<Row>({
  caption,
  columns,
  rows,
  rowKey,
  sort,
  onSortChange,
  rowActions,
  selection,
  loading = false,
  skeletonRows = 5,
  empty,
  className,
}: TableProps<Row>) {
  const { t } = useTranslation('common');
  const keys = rows.map(rowKey);
  const span = columns.length + (selection ? 1 : 0) + (rowActions ? 1 : 0);

  const heading = (column: Column<Row>) => {
    const sorted = sort?.column === column.key ? sort.direction : undefined;
    if (!column.sortable) {
      return column.header;
    }
    return (
      <button
        type="button"
        className={styles['sort']}
        data-sorted={sorted}
        onClick={() => onSortChange?.(nextSort(sort, column.key))}
      >
        {column.header}
        <span className={styles['sortGlyph']} aria-hidden="true">
          {sorted !== 'descending' && <ChevronUp size={12} />}
          {sorted !== 'ascending' && <ChevronDown size={12} />}
        </span>
      </button>
    );
  };

  const body = (): ReactNode => {
    if (loading) {
      return Array.from({ length: skeletonRows }, (_, index) => (
        <tr key={index} role="row" className={styles['row']} data-skeleton="">
          {selection && <td role="cell" className={styles['selectCell']} />}
          {columns.map((column, at) => (
            <td key={column.key} role="cell" className={cx(styles['cell'], at === 0 && styles['titleCell'])}>
              <Skeleton width={skeletonWidths[(index + at) % skeletonWidths.length] ?? 'full'} />
            </td>
          ))}
          {rowActions && <td role="cell" className={styles['actionsCell']} />}
        </tr>
      ));
    }
    if (rows.length === 0) {
      return empty === undefined ? null : (
        <tr role="row" className={styles['emptyRow']}>
          <td role="cell" colSpan={span}>
            {empty}
          </td>
        </tr>
      );
    }
    return rows.map((row, index) => {
      const key = keys[index] ?? '';
      const chosen = selection?.selected.has(key) ?? false;
      return (
        <tr key={key} role="row" className={styles['row']} data-selected={chosen ? '' : undefined}>
          {selection && (
            <td role="cell" className={styles['selectCell']}>
              <Checkbox
                className={styles['box']}
                label={
                  <span className={a11y['visuallyHidden']}>
                    {t('ui.selectRow', { name: selection.rowLabel(row) })}
                  </span>
                }
                checked={chosen}
                onCheckedChange={(next) => {
                  const updated = new Set(selection.selected);
                  if (next === true) {
                    updated.add(key);
                  } else {
                    updated.delete(key);
                  }
                  selection.onChange(updated);
                }}
              />
            </td>
          )}
          {columns.map((column, at) => (
            <td
              key={column.key}
              role="cell"
              className={cx(
                styles['cell'],
                at === 0 && styles['titleCell'],
                column.numeric && styles['numeric'],
              )}
            >
              {at > 0 && <span className={styles['label']}>{column.header}</span>}
              <span className={styles['value']}>{column.cell(row)}</span>
            </td>
          ))}
          {rowActions && (
            <td role="cell" className={styles['actionsCell']}>
              {rowActions(row)}
            </td>
          )}
        </tr>
      );
    });
  };

  return (
    <div className={cx(styles['frame'], className)}>
      <table role="table" className={styles['table']} aria-busy={loading || undefined}>
        <caption className={a11y['visuallyHidden']}>{caption}</caption>
        <thead role="rowgroup" className={styles['head']}>
          <tr role="row">
            {selection && (
              <th scope="col" role="columnheader" className={styles['selectCell']}>
                <Checkbox
                  className={styles['box']}
                  label={<span className={a11y['visuallyHidden']}>{t('ui.selectAllRows')}</span>}
                  checked={headerState(keys, selection.selected)}
                  disabled={loading || rows.length === 0}
                  onCheckedChange={() => {
                    selection.onChange(toggleAll(keys, selection.selected));
                  }}
                />
              </th>
            )}
            {columns.map((column) => {
              const sorted = sort?.column === column.key ? sort.direction : undefined;
              return (
                <th
                  key={column.key}
                  scope="col"
                  role="columnheader"
                  className={cx(styles['headCell'], column.numeric && styles['numeric'])}
                  aria-sort={sorted}
                >
                  {heading(column)}
                </th>
              );
            })}
            {rowActions && (
              <th scope="col" role="columnheader" className={styles['actionsCell']}>
                <span className={a11y['visuallyHidden']}>{t('ui.rowActions')}</span>
              </th>
            )}
          </tr>
        </thead>
        <tbody role="rowgroup">{body()}</tbody>
      </table>
      <span className={a11y['visuallyHidden']} role="status">
        {loading ? t('loading') : ''}
      </span>
    </div>
  );
}
/* eslint-enable jsx-a11y/no-redundant-roles, jsx-a11y/no-interactive-element-to-noninteractive-role */
