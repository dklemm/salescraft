import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import fc from 'fast-check';
import { useState } from 'react';

import { Button, IconButton, Icon } from '../base';
import { renderUi } from '../base/testing';
import { Menu, MenuItem } from '../overlay';
import { EmptyState } from './EmptyState';
import { headerState, nextSort, Table, toggleAll, type Column, type TableSort } from './Table';
import tableCss from './Table.module.css?raw';

interface Person {
  id: string;
  name: string;
  email: string;
  deals: number;
}

const people: Person[] = [
  { id: 'p1', name: 'Ana Lima', email: 'ana@example.com', deals: 12 },
  { id: 'p2', name: 'Bo Berg', email: 'bo@example.com', deals: 3 },
  { id: 'p3', name: 'Chen Wu', email: 'chen@example.com', deals: 7 },
];

const columns: Column<Person>[] = [
  { key: 'name', header: 'Name', cell: (p) => p.name, sortable: true },
  { key: 'email', header: 'Email', cell: (p) => p.email },
  { key: 'deals', header: 'Deals', cell: (p) => p.deals, sortable: true, numeric: true },
];

const rowKey = (p: Person) => p.id;

// A caller that sorts, as a screen would: the table shows the sort and asks for another.
function SortedPeople({ onSort }: { onSort?: (sort: TableSort) => void }) {
  const [sort, setSort] = useState<TableSort>({ column: 'name', direction: 'ascending' });
  const rows = [...people].sort((a, b) => {
    const order = sort.column === 'deals' ? a.deals - b.deals : a.name.localeCompare(b.name);
    return sort.direction === 'ascending' ? order : -order;
  });
  return (
    <Table
      caption="People"
      columns={columns}
      rows={rows}
      rowKey={rowKey}
      sort={sort}
      onSortChange={(next) => {
        setSort(next);
        onSort?.(next);
      }}
    />
  );
}

function SelectablePeople({ initial = [] as string[], onChange = vi.fn() }) {
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set(initial));
  return (
    <Table
      caption="People"
      columns={columns}
      rows={people}
      rowKey={rowKey}
      selection={{
        selected,
        rowLabel: (p) => p.name,
        onChange: (next) => {
          setSelected(next);
          onChange(next);
        },
      }}
    />
  );
}

/** The cells (or headers) of a row, exactly as many as expected. */
function cellsOf(cells: HTMLElement[], count: 3): [HTMLElement, HTMLElement, HTMLElement];
function cellsOf(cells: HTMLElement[], count: 4): [HTMLElement, HTMLElement, HTMLElement, HTMLElement];
function cellsOf(cells: HTMLElement[], count: number): HTMLElement[] {
  expect(cells).toHaveLength(count);
  return cells;
}

const names = () =>
  screen
    .getAllByRole('row')
    .slice(1)
    .map((row) => within(row).getAllByRole('cell')[0]?.textContent);

describe('Table', () => {
  it('is a table named by its caption, with a column header per column and a row per record', () => {
    renderUi(<Table caption="People" columns={columns} rows={people} rowKey={rowKey} />);
    const table = screen.getByRole('table', { name: 'People' });
    expect(
      within(table)
        .getAllByRole('columnheader')
        .map((h) => h.textContent),
    ).toEqual(['Name', 'Email', 'Deals']);
    expect(within(table).getAllByRole('row')).toHaveLength(4);
    expect(table).not.toHaveAttribute('aria-busy');
    expect(screen.getByRole('status')).toBeEmptyDOMElement();
  });

  it('keeps the header in view while the page scrolls', () => {
    expect(tableCss).toMatch(/\.headCell,[^{]*\{[^}]*position: sticky;[^}]*top: 0;/);
    // overflow: hidden on the frame would make it the scroll container and stop the header sticking.
    expect(tableCss).toMatch(/\.frame\s*\{[^}]*overflow: clip;/);
  });

  it('never grows wider than its frame, so the last columns and the row actions stay in reach', () => {
    // The frame clips (for the sticky header) and cannot scroll sideways: headings and values wrap,
    // even inside a word, so the columns shrink to the frame instead of being cut off.
    const head = /\.headCell,[^{]*\{([^}]*)\}/.exec(tableCss)?.[1] ?? '';
    expect(head).toMatch(/overflow-wrap: anywhere;/);
    expect(head).not.toMatch(/white-space: nowrap;/);
    expect(tableCss).toMatch(/\.value\s*\{[^}]*overflow-wrap: anywhere;/);
    expect(tableCss).not.toMatch(/\.table\s*\{[^}]*(?:min-width|table-layout: fixed)/);
  });

  it('names every element’s table role explicitly, so the stacked cards keep them in WebKit', () => {
    renderUi(
      <Table
        caption="People"
        columns={columns}
        rows={people}
        rowKey={rowKey}
        selection={{ selected: new Set(), onChange: () => undefined, rowLabel: (p) => p.name }}
        rowActions={() => <Button>Edit</Button>}
      />,
    );
    const table = screen.getByRole('table', { name: 'People' });
    expect(table).toHaveAttribute('role', 'table');
    for (const group of table.querySelectorAll('thead, tbody'))
      expect(group).toHaveAttribute('role', 'rowgroup');
    for (const row of table.querySelectorAll('tr')) expect(row).toHaveAttribute('role', 'row');
    const headers = table.querySelectorAll('th');
    expect(headers).toHaveLength(5);
    for (const header of headers) expect(header).toHaveAttribute('role', 'columnheader');
    const cells = table.querySelectorAll('td');
    expect(cells).toHaveLength(15);
    for (const cell of cells) expect(cell).toHaveAttribute('role', 'cell');
  });

  it('keeps the roles on its placeholder and empty rows', () => {
    const { unmount } = renderUi(
      <Table caption="People" columns={columns} rows={[]} rowKey={rowKey} loading rowActions={() => null} />,
    );
    for (const el of document.querySelectorAll('tr')) expect(el).toHaveAttribute('role', 'row');
    for (const el of document.querySelectorAll('td')) expect(el).toHaveAttribute('role', 'cell');
    unmount();
    renderUi(<Table caption="People" columns={columns} rows={[]} rowKey={rowKey} empty="No people" />);
    const empty = screen.getByRole('cell', { name: 'No people' });
    expect(empty.parentElement).toHaveAttribute('role', 'row');
  });

  describe('sorting', () => {
    it('marks the sorted column with aria-sort and leaves the others unmarked', () => {
      renderUi(<SortedPeople />);
      const [name, email, deals] = cellsOf(screen.getAllByRole('columnheader'), 3);
      expect(name).toHaveAttribute('aria-sort', 'ascending');
      expect(email).not.toHaveAttribute('aria-sort');
      expect(deals).not.toHaveAttribute('aria-sort');
      expect(within(email).queryByRole('button')).toBeNull();
      expect(names()).toEqual(['Ana Lima', 'Bo Berg', 'Chen Wu']);
    });

    it('asks for the other direction on the sorted column, ascending on another', async () => {
      const user = userEvent.setup();
      const onSort = vi.fn();
      renderUi(<SortedPeople onSort={onSort} />);
      await user.click(screen.getByRole('button', { name: 'Name' }));
      expect(onSort).toHaveBeenLastCalledWith({ column: 'name', direction: 'descending' });
      expect(screen.getAllByRole('columnheader')[0]).toHaveAttribute('aria-sort', 'descending');
      expect(names()).toEqual(['Chen Wu', 'Bo Berg', 'Ana Lima']);

      await user.click(screen.getByRole('button', { name: 'Deals' }));
      expect(onSort).toHaveBeenLastCalledWith({ column: 'deals', direction: 'ascending' });
      expect(screen.getAllByRole('columnheader')[0]).not.toHaveAttribute('aria-sort');
      expect(screen.getAllByRole('columnheader')[2]).toHaveAttribute('aria-sort', 'ascending');
      expect(names()).toEqual(['Bo Berg', 'Chen Wu', 'Ana Lima']);
    });

    it('sorts from the keyboard', async () => {
      const user = userEvent.setup();
      const onSort = vi.fn();
      renderUi(<SortedPeople onSort={onSort} />);
      await user.tab();
      expect(screen.getByRole('button', { name: 'Name' })).toHaveFocus();
      await user.keyboard('{Enter}');
      expect(onSort).toHaveBeenLastCalledWith({ column: 'name', direction: 'descending' });
      await user.tab();
      expect(screen.getByRole('button', { name: 'Deals' })).toHaveFocus();
      await user.keyboard(' ');
      expect(onSort).toHaveBeenLastCalledWith({ column: 'deals', direction: 'ascending' });
    });

    it('nextSort flips the sorted column and starts any other ascending', () => {
      const direction = fc.constantFrom('ascending' as const, 'descending' as const);
      fc.assert(
        fc.property(
          fc.option(fc.record({ column: fc.string(), direction })),
          fc.string(),
          (current, column) => {
            const next = nextSort(current ?? undefined, column);
            expect(next.column).toBe(column);
            if (current?.column === column) {
              expect(next.direction).not.toBe(current.direction);
              expect(nextSort(next, column)).toEqual(current);
            } else {
              expect(next.direction).toBe('ascending');
            }
          },
        ),
      );
    });
  });

  describe('selection', () => {
    it('names each row checkbox by its row and the header checkbox by what it does', () => {
      renderUi(<SelectablePeople />);
      expect(screen.getByRole('checkbox', { name: 'Select all rows' })).not.toBeChecked();
      for (const person of people) {
        expect(screen.getByRole('checkbox', { name: `Select ${person.name}` })).not.toBeChecked();
      }
    });

    it('chooses rows one by one, the header showing some and then all', async () => {
      const user = userEvent.setup();
      const onChange = vi.fn();
      renderUi(<SelectablePeople onChange={onChange} />);
      const all = screen.getByRole('checkbox', { name: 'Select all rows' });

      await user.click(screen.getByRole('checkbox', { name: 'Select Bo Berg' }));
      expect(onChange).toHaveBeenLastCalledWith(new Set(['p2']));
      expect(all).toBePartiallyChecked();
      expect(screen.getByRole('checkbox', { name: 'Select Bo Berg' }).closest('tr')).toHaveAttribute(
        'data-selected',
      );

      await user.click(screen.getByRole('checkbox', { name: 'Select Ana Lima' }));
      await user.click(screen.getByRole('checkbox', { name: 'Select Chen Wu' }));
      expect(all).toBeChecked();

      await user.click(screen.getByRole('checkbox', { name: 'Select Bo Berg' }));
      expect(onChange).toHaveBeenLastCalledWith(new Set(['p1', 'p3']));
    });

    it('chooses every row from the header, and none when all were chosen', async () => {
      const user = userEvent.setup();
      const onChange = vi.fn();
      renderUi(<SelectablePeople initial={['p1', 'elsewhere']} onChange={onChange} />);
      const all = screen.getByRole('checkbox', { name: 'Select all rows' });
      expect(all).toBePartiallyChecked();

      await user.click(all);
      expect(onChange).toHaveBeenLastCalledWith(new Set(['p1', 'elsewhere', 'p2', 'p3']));
      expect(all).toBeChecked();

      await user.click(all);
      // Rows on another page stay chosen.
      expect(onChange).toHaveBeenLastCalledWith(new Set(['elsewhere']));
      expect(all).not.toBeChecked();
    });

    it('toggles a row with Space from the keyboard', async () => {
      const user = userEvent.setup();
      const onChange = vi.fn();
      renderUi(<SelectablePeople onChange={onChange} />);
      await user.tab();
      expect(screen.getByRole('checkbox', { name: 'Select all rows' })).toHaveFocus();
      // Then the sortable headings, then the rows.
      await user.tab();
      expect(screen.getByRole('button', { name: 'Name' })).toHaveFocus();
      await user.tab();
      await user.tab();
      expect(screen.getByRole('checkbox', { name: 'Select Ana Lima' })).toHaveFocus();
      await user.keyboard(' ');
      expect(onChange).toHaveBeenLastCalledWith(new Set(['p1']));
    });

    it('says the labels in the reader’s language', () => {
      renderUi(<SelectablePeople />, 'de-CH');
      expect(screen.getByRole('checkbox', { name: 'Alle Zeilen auswählen' })).toBeInTheDocument();
      expect(screen.getByRole('checkbox', { name: 'Ana Lima auswählen' })).toBeInTheDocument();
    });

    it('headerState and toggleAll: the header leads to all or none, and keeps rows not on the table', () => {
      const key = fc.constantFrom('a', 'b', 'c', 'd', 'e', 'f');
      fc.assert(
        fc.property(
          fc.uniqueArray(key, { minLength: 1 }),
          fc.array(key),
          (keys: string[], chosen: string[]) => {
            const selected = new Set(chosen);
            const state = headerState(keys, selected);
            const next = toggleAll(keys, selected);
            expect(headerState(keys, next)).toBe(state !== true);
            for (const other of chosen.filter((k) => !keys.includes(k))) {
              expect(next.has(other)).toBe(true);
            }
            for (const k of next) {
              expect(keys.includes(k) || selected.has(k)).toBe(true);
            }
            // The caller's set is never changed in place.
            expect(selected).toEqual(new Set(chosen));
          },
        ),
      );
    });
  });

  it('puts the row actions at the end of each row, under a header named for screen readers', async () => {
    const user = userEvent.setup();
    const onEdit = vi.fn();
    renderUi(
      <Table
        caption="People"
        columns={columns}
        rows={people}
        rowKey={rowKey}
        rowActions={(p) => (
          <Menu
            trigger={<IconButton label={`Actions for ${p.name}`} icon={<Icon.ChevronDown size={16} />} />}
          >
            <MenuItem
              onSelect={() => {
                onEdit(p.id);
              }}
            >
              Change role and access
            </MenuItem>
          </Menu>
        )}
      />,
    );
    const headers = screen.getAllByRole('columnheader');
    expect(headers.at(-1)).toHaveTextContent('Row actions');
    const chen = screen.getByRole('row', { name: /Chen Wu/ });
    const [, , , actions] = cellsOf(within(chen).getAllByRole('cell'), 4);
    await user.click(within(actions).getByRole('button', { name: 'Actions for Chen Wu' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Change role and access' }));
    expect(onEdit).toHaveBeenCalledWith('p3');
  });

  it('shows placeholder rows while loading, busy and announced, the header checkbox off', () => {
    renderUi(
      <Table
        caption="People"
        columns={columns}
        rows={people}
        rowKey={rowKey}
        loading
        skeletonRows={3}
        rowActions={() => <Button>Edit</Button>}
        selection={{ selected: new Set(), onChange: vi.fn(), rowLabel: (p) => p.name }}
      />,
    );
    const table = screen.getByRole('table', { name: 'People' });
    expect(table).toHaveAttribute('aria-busy', 'true');
    expect(screen.getByRole('status')).toHaveTextContent('Loading…');
    const rows = within(table).getAllByRole('row').slice(1);
    expect(rows).toHaveLength(3);
    for (const row of rows) {
      // A cell for the checkbox, one per column, one for the actions; nothing but placeholders.
      expect(within(row).getAllByRole('cell')).toHaveLength(5);
      expect(row.querySelectorAll('[data-skeleton]')).toHaveLength(3);
      expect(row).toHaveTextContent('');
    }
    expect(screen.queryByText('Ana Lima')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull();
    expect(screen.getByRole('checkbox', { name: 'Select all rows' })).toBeDisabled();
  });

  it('shows five placeholder rows by default', () => {
    renderUi(<Table caption="People" columns={columns} rows={[]} rowKey={rowKey} loading />);
    expect(screen.getAllByRole('row').slice(1)).toHaveLength(5);
  });

  it('shows its empty state across every column when there are no rows', async () => {
    const user = userEvent.setup();
    const onInvite = vi.fn();
    renderUi(
      <Table
        caption="People"
        columns={columns}
        rows={[]}
        rowKey={rowKey}
        rowActions={() => null}
        selection={{ selected: new Set(), onChange: vi.fn(), rowLabel: (p) => p.name }}
        empty={<EmptyState title="No people yet" action={<Button onClick={onInvite}>Add a person</Button>} />}
      />,
    );
    const cell = screen.getByRole('cell');
    expect(cell).toHaveAttribute('colspan', '5');
    expect(within(cell).getByRole('heading', { name: 'No people yet' })).toBeInTheDocument();
    await user.click(within(cell).getByRole('button', { name: 'Add a person' }));
    expect(onInvite).toHaveBeenCalledOnce();
    expect(screen.getByRole('checkbox', { name: 'Select all rows' })).toBeDisabled();
  });

  it('shows no rows at all when it is empty and has no empty state', () => {
    renderUi(<Table caption="People" columns={columns} rows={[]} rowKey={rowKey} />);
    expect(screen.getAllByRole('row')).toHaveLength(1);
  });

  describe('at phone width', () => {
    it('labels every value but the first with its column’s name, for the stacked card', () => {
      renderUi(<Table caption="People" columns={columns} rows={people} rowKey={rowKey} />);
      for (const row of screen.getAllByRole('row').slice(1)) {
        const [title, email, deals] = cellsOf(within(row).getAllByRole('cell'), 3);
        expect(within(title).queryByText('Name')).toBeNull();
        expect(within(email).getByText('Email')).toBeInTheDocument();
        expect(within(deals).getByText('Deals')).toBeInTheDocument();
      }
    });

    it('stacks each row into a card below 40 rem, showing the labels only there', () => {
      const stacked = /@media \(max-width: 40rem\)\s*\{([\s\S]*)\}\s*$/.exec(tableCss)?.[1] ?? '';
      expect(stacked).toMatch(/\.row\s*\{[^}]*display: flex;[^}]*border: 1px solid var\(--border\);/);
      expect(stacked).toMatch(/\.label\s*\{[^}]*display: block;/);
      expect(stacked).toMatch(/\.head\s*\{[^}]*clip-path: inset\(50%\);/);
      // On a wide screen the column headers name the values, so the labels are not shown.
      expect(tableCss.slice(0, tableCss.indexOf('@media'))).toMatch(/\.label\s*\{\s*display: none;\s*\}/);
    });
  });

  it('aligns numbers to the end', () => {
    renderUi(<Table caption="People" columns={columns} rows={people} rowKey={rowKey} />);
    const deals = screen.getAllByRole('columnheader')[2];
    const name = screen.getAllByRole('columnheader')[0];
    expect(deals?.className).not.toBe(name?.className);
    expect(tableCss).toMatch(/\.numeric\s*\{\s*text-align: end;/);
  });
});
