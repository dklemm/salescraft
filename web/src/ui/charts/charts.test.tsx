// The chart components (docs/proposals/reports.md §3.5 and §5, docs/SPEC.md R-5.1.17): each chart's
// table, accessible names and legend; one tab stop with the arrow keys between bars; keyboard focus
// shows the tooltip and Escape closes it; selection by click and keyboard; series told apart by fill.
import { act, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { renderUi } from '../base/testing';
import { BarList, ChartFrame, ColumnChart, datumTable, StatTile, type ChartDatum, type ChartSeries } from '.';
import { FALLBACK_WIDTH } from './behaviour';

const money = (value: number) =>
  new Intl.NumberFormat('en-US', { style: 'currency', currency: 'EUR', maximumFractionDigits: 0 }).format(
    value,
  );

const weighted: ChartSeries = { key: 'weighted', label: 'Weighted', colour: 1, fill: 'hatch' };
const total: ChartSeries = { key: 'total', label: 'Total', colour: 1, fill: 'outline' };

const stages: ChartDatum[] = [
  { key: 's1', label: 'Qualified', values: { weighted: 4000, total: 40000 }, note: '50% went on' },
  { key: 's2', label: 'Proposal', values: { weighted: 15000, total: 30000 } },
  { key: 's3', label: 'Negotiation', values: { total: 0 } },
];

function Pipeline({ onSelect }: { onSelect?: (datum: ChartDatum) => void }) {
  return (
    <ChartFrame
      title="Pipeline by stage"
      series={[weighted, total]}
      table={datumTable({
        data: stages,
        series: [weighted, total],
        formatValue: money,
        labelHeader: 'Stage',
        noteHeader: 'Conversion',
      })}
    >
      <BarList data={stages} series={weighted} behind={total} formatValue={money} onSelect={onSelect} />
    </ChartFrame>
  );
}

const won: ChartSeries = { key: 'won', label: 'Won', colour: 2, fill: 'solid' };
const lost: ChartSeries = { key: 'lost', label: 'Lost', colour: 4, fill: 'hatch' };
const months: ChartDatum[] = [
  { key: '2027-01', label: 'Jan', values: { won: 3, lost: 1 } },
  { key: '2027-02', label: 'Feb', values: { won: 0, lost: 2 } },
  { key: '2027-03', label: 'Mar', values: { won: 5 } },
];
const count = (value: number) => String(value);

function WinLoss({ onSelect }: { onSelect?: (datum: ChartDatum) => void }) {
  return (
    <ChartFrame
      title="Won and lost by month"
      series={[won, lost]}
      table={datumTable({ data: months, series: [won, lost], formatValue: count, labelHeader: 'Month' })}
    >
      <ColumnChart
        data={months}
        series={[won, lost]}
        layout="grouped"
        integer
        formatValue={count}
        onSelect={onSelect}
      />
    </ChartFrame>
  );
}

describe('ChartFrame', () => {
  it('names the figure and the chart by its caption and shows a legend of the series', () => {
    renderUi(<Pipeline />);
    expect(screen.getByRole('figure', { name: 'Pipeline by stage' })).toBeInTheDocument();
    expect(screen.getByRole('group', { name: 'Pipeline by stage' })).toBeInTheDocument();
    const legend = screen.getByRole('list', { name: 'Legend' });
    expect(
      within(legend)
        .getAllByRole('listitem')
        .map((item) => item.textContent),
    ).toEqual(['Weighted', 'Total']);
  });

  it('shows the same data as a table, and the chart again', async () => {
    const user = userEvent.setup();
    renderUi(<Pipeline />);
    await user.click(screen.getByRole('button', { name: 'Show as table' }));
    const table = screen.getByRole('table', { name: 'Pipeline by stage' });
    expect(
      within(table)
        .getAllByRole('columnheader')
        .map((h) => h.textContent),
    ).toEqual(['Stage', 'Weighted', 'Total', 'Conversion']);
    const rows = within(table).getAllByRole('row').slice(1);
    expect(
      rows.map((row) =>
        within(row)
          .getAllByRole('cell')
          .map((cell) => cell.lastChild?.textContent),
      ),
    ).toEqual([
      ['Qualified', '€4,000', '€40,000', '50% went on'],
      ['Proposal', '€15,000', '€30,000', ''],
      ['Negotiation', '€0', '€0', ''],
    ]);
    expect(screen.queryByRole('group', { name: 'Pipeline by stage' })).not.toBeInTheDocument();
    expect(screen.queryByRole('list', { name: 'Legend' })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Show as chart' }));
    expect(screen.getByRole('group', { name: 'Pipeline by stage' })).toBeInTheDocument();
  });

  it('leaves the notes column out when no datum has a note', async () => {
    const user = userEvent.setup();
    renderUi(<WinLoss />);
    await user.click(screen.getByRole('button', { name: 'Show as table' }));
    expect(screen.getAllByRole('columnheader').map((h) => h.textContent)).toEqual(['Month', 'Won', 'Lost']);
    expect(screen.getAllByRole('cell').map((cell) => cell.lastChild?.textContent)).toEqual([
      'Jan',
      '3',
      '1',
      'Feb',
      '0',
      '2',
      'Mar',
      '5',
      '0',
    ]);
  });

  it('speaks the reader’s language', async () => {
    const user = userEvent.setup();
    renderUi(<Pipeline />, 'de-CH');
    expect(screen.getByRole('list', { name: 'Legende' })).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Als Tabelle anzeigen' }));
    expect(screen.getByRole('button', { name: 'Als Diagramm anzeigen' })).toBeInTheDocument();
  });
});

describe('BarList', () => {
  it('names each row with its values and note', () => {
    renderUi(<Pipeline />);
    expect(screen.getAllByRole('img').map((row) => row.getAttribute('aria-label'))).toEqual([
      'Qualified: Weighted: €4,000, Total: €40,000. 50% went on',
      'Proposal: Weighted: €15,000, Total: €30,000',
      'Negotiation: Weighted: €0, Total: €0',
    ]);
  });

  it('draws the longest bar across the width, the bar in front hatched and the one behind outlined', () => {
    renderUi(<Pipeline />);
    const [qualified, proposal, negotiation] = screen.getAllByRole('img');
    const bars = (row: HTMLElement | undefined) => Array.from(row?.querySelectorAll('svg rect') ?? []);
    const [behind, front] = bars(qualified);
    expect(behind?.getAttribute('width')).toBe(String(FALLBACK_WIDTH - 1));
    expect(Number(front?.getAttribute('width'))).toBeCloseTo(FALLBACK_WIDTH / 10 - 1, 6);
    expect(front?.getAttribute('fill')).toMatch(/^url\(#[A-Za-z0-9-]+-hatch-1\)$/);
    expect(behind?.getAttribute('fill')).toBeNull();
    // The hatch the bar names exists in the page.
    const id = /^url\(#(.+)\)$/.exec(front?.getAttribute('fill') ?? '')?.[1] ?? '';
    expect(document.getElementById(id)?.tagName.toLowerCase()).toBe('pattern');
    expect(bars(proposal)).toHaveLength(2);
    // Nothing is drawn for a zero: no stray line.
    expect(bars(negotiation)).toHaveLength(0);
  });

  it('is one tab stop; the arrow keys, Home and End move between the rows', async () => {
    const user = userEvent.setup();
    renderUi(<Pipeline />);
    const rows = screen.getAllByRole('img');
    await user.tab();
    await user.tab(); // past "Show as table"
    expect(rows[0]).toHaveFocus();
    await user.keyboard('{ArrowDown}');
    expect(rows[1]).toHaveFocus();
    expect(rows.map((row) => row.tabIndex)).toEqual([-1, 0, -1]);
    await user.keyboard('{End}');
    expect(rows[2]).toHaveFocus();
    await user.keyboard('{ArrowDown}');
    expect(rows[2]).toHaveFocus();
    await user.keyboard('{Home}');
    expect(rows[0]).toHaveFocus();
    await user.keyboard('{ArrowUp}');
    expect(rows[0]).toHaveFocus();
    await user.tab();
    expect(document.body).toHaveFocus();
  });

  it('shows a row’s values in a tooltip on focus, which Escape closes', async () => {
    const user = userEvent.setup();
    renderUi(<Pipeline />);
    await user.tab();
    await user.tab();
    const tooltip = await screen.findByRole('tooltip');
    expect(tooltip).toHaveTextContent('Qualified');
    expect(tooltip).toHaveTextContent('Weighted: €4,000');
    expect(tooltip).toHaveTextContent('Total: €40,000');
    expect(tooltip).toHaveTextContent('50% went on');
    // The name already says it: the tooltip does not describe the row a second time.
    expect(screen.getAllByRole('img')[0]).not.toHaveAttribute('aria-describedby');
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('tooltip')).not.toBeInTheDocument();
    expect(screen.getAllByRole('img')[0]).toHaveFocus();
  });

  it('draws the tooltip on the raised surface, where the swatches are checked (colours.test.ts)', async () => {
    const user = userEvent.setup();
    renderUi(<Pipeline />);
    await user.hover(screen.getByRole('img', { name: /^Proposal:/ }));
    await screen.findByRole('tooltip');
    const content = document.querySelector('[data-radix-popper-content-wrapper] > *');
    expect(content?.className).toMatch(/tooltipRaised/);
  });

  it('writes each tooltip line through the catalogue, with French spacing before the colon', async () => {
    const user = userEvent.setup();
    renderUi(<Pipeline />, 'fr');
    await user.hover(screen.getByRole('img', { name: /^Proposal\s:/ }));
    const tooltip = await screen.findByRole('tooltip');
    expect(tooltip).toHaveTextContent(/Weighted\s:\s/);
    expect(tooltip).not.toHaveTextContent(/Weighted:/);
  });

  it('shows the tooltip on hover', async () => {
    const user = userEvent.setup();
    renderUi(<Pipeline />);
    await user.hover(screen.getByRole('img', { name: /^Proposal:/ }));
    expect(await screen.findByRole('tooltip')).toHaveTextContent('Proposal');
  });

  it('makes rows buttons when they can be selected, by click, Enter and Space', async () => {
    const user = userEvent.setup();
    const onSelect = vi.fn();
    renderUi(<Pipeline onSelect={onSelect} />);
    expect(screen.queryAllByRole('img')).toHaveLength(0);
    // A row that is a button is named by the text it shows and described by its values with their
    // series (docs/SPEC.md R-5.1.17, WCAG 2.5.3 Label in Name); the description holds the values
    // alone, not the label or the note the name already says.
    const proposal = screen.getByRole('button', { name: /^Proposal / });
    expect(proposal).toHaveAccessibleDescription('Weighted: €15,000, Total: €30,000');
    const qualified = screen.getByRole('button', { name: /^Qualified / });
    expect(qualified).toHaveAccessibleName(/50% went on$/);
    expect(qualified).toHaveAccessibleDescription('Weighted: €4,000, Total: €40,000');
    await user.click(proposal);
    expect(onSelect).toHaveBeenLastCalledWith(stages[1]);
    act(() => {
      screen.getByRole('button', { name: /^Qualified / }).focus();
    });
    await user.keyboard('{Enter}');
    expect(onSelect).toHaveBeenLastCalledWith(stages[0]);
    await user.keyboard('{ArrowDown}{ArrowDown} ');
    expect(onSelect).toHaveBeenLastCalledWith(stages[2]);
    expect(onSelect).toHaveBeenCalledTimes(3);
  });

  it('takes the width it is given', () => {
    let report: ResizeObserverCallback = () => undefined;
    const original = globalThis.ResizeObserver;
    globalThis.ResizeObserver = class {
      constructor(callback: ResizeObserverCallback) {
        report = callback;
      }
      observe() {
        return undefined;
      }
      unobserve() {
        return undefined;
      }
      disconnect() {
        return undefined;
      }
    };
    try {
      renderUi(<Pipeline />);
      act(() => {
        report([{ contentRect: { width: 300.7 } } as ResizeObserverEntry], {} as ResizeObserver);
      });
      const svg = screen.getAllByRole('img')[0]?.querySelector('svg');
      expect(svg?.getAttribute('viewBox')).toBe('0 0 300 12');
      expect(svg?.querySelector('rect')?.getAttribute('width')).toBe('299');
    } finally {
      globalThis.ResizeObserver = original;
    }
  });
});

describe('ColumnChart', () => {
  it('names each column with its values, one tab stop for all', async () => {
    const user = userEvent.setup();
    renderUi(<WinLoss />);
    const columns = screen.getAllByRole('img');
    expect(columns.map((column) => column.getAttribute('aria-label'))).toEqual([
      'Jan: Won: 3, Lost: 1',
      'Feb: Won: 0, Lost: 2',
      'Mar: Won: 5, Lost: 0',
    ]);
    await user.tab();
    await user.tab();
    expect(columns[0]).toHaveFocus();
    await user.keyboard('{ArrowRight}');
    expect(columns[1]).toHaveFocus();
    expect(await screen.findByRole('tooltip')).toHaveTextContent('Feb');
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('tooltip')).not.toBeInTheDocument();
  });

  it('draws an axis of whole-number ticks and the bucket labels', () => {
    renderUi(<WinLoss />);
    const svg = screen.getByRole('group', { name: 'Won and lost by month' });
    const texts = Array.from(svg.querySelectorAll('text'), (t) => t.textContent);
    expect(texts).toEqual(['0', '1', '2', '3', '4', '5', 'Jan', 'Feb', 'Mar']);
  });

  it('groups the series side by side, solid and hatched, nothing drawn for a zero', () => {
    renderUi(<WinLoss />);
    const [jan, feb] = screen.getAllByRole('img');
    const janMarks = Array.from(jan?.querySelectorAll('rect') ?? []);
    // The hover area, won, lost and the focus ring.
    expect(janMarks).toHaveLength(4);
    const [, wonMark, lostMark] = janMarks;
    expect(wonMark?.getAttribute('fill')).toBeNull();
    expect(lostMark?.getAttribute('fill')).toMatch(/-hatch-4\)$/);
    expect(Number(wonMark?.getAttribute('x'))).toBeLessThan(Number(lostMark?.getAttribute('x')));
    expect(Number(wonMark?.getAttribute('height'))).toBeCloseTo(
      3 * Number(lostMark?.getAttribute('height')),
      6,
    );
    // February won nothing: its column has the hover area, lost and the focus ring.
    expect(Array.from(feb?.querySelectorAll('rect') ?? [])).toHaveLength(3);
  });

  it('stacks the series and selects a column by click or keyboard', async () => {
    const user = userEvent.setup();
    const onSelect = vi.fn();
    renderUi(
      <ChartFrame
        title="Forecast"
        table={datumTable({ data: months, series: [won, lost], formatValue: count, labelHeader: 'Month' })}
      >
        <ColumnChart data={months} series={[won, lost]} formatValue={count} onSelect={onSelect} />
      </ChartFrame>,
    );
    expect(screen.queryByRole('list', { name: 'Legend' })).not.toBeInTheDocument();
    const jan = screen.getByRole('button', { name: /^Jan:/ });
    const [, wonMark, lostMark] = Array.from(jan.querySelectorAll('rect'));
    expect(wonMark?.getAttribute('x')).toBe(lostMark?.getAttribute('x'));
    const lostBottom = Number(lostMark?.getAttribute('y')) + Number(lostMark?.getAttribute('height'));
    expect(lostBottom).toBeCloseTo(Number(wonMark?.getAttribute('y')), 6);
    await user.click(screen.getByRole('button', { name: /^Mar:/ }));
    expect(onSelect).toHaveBeenLastCalledWith(months[2]);
    act(() => {
      jan.focus();
    });
    await user.keyboard(' ');
    expect(onSelect).toHaveBeenLastCalledWith(months[0]);
  });

  it('formats the axis in compact notation by default, in the reader’s locale', () => {
    const big: ChartDatum[] = [{ key: 'q', label: 'Q1', values: { won: 1_500_000 } }];
    renderUi(
      <ChartFrame
        title="Big"
        table={datumTable({ data: big, series: [won], formatValue: count, labelHeader: 'Q' })}
      >
        <ColumnChart data={big} series={[won]} formatValue={count} />
      </ChartFrame>,
      'de-DE',
    );
    const ticks = Array.from(
      screen.getByRole('group', { name: 'Big' }).querySelectorAll('text'),
      (t) => t.textContent,
    );
    expect(ticks).toContain(
      new Intl.NumberFormat('de-DE', { notation: 'compact', maximumFractionDigits: 1 }).format(1_500_000),
    );
  });

  it('thins out the labels of many narrow columns, each column keeping its name', () => {
    const weeks: ChartDatum[] = Array.from({ length: 30 }, (_, i) => ({
      key: String(i),
      label: `Week ${String(i + 1)}`,
      values: { won: i },
    }));
    renderUi(
      <ChartFrame
        title="Weeks"
        table={datumTable({ data: weeks, series: [won], formatValue: count, labelHeader: 'Week' })}
      >
        <ColumnChart data={weeks} series={[won]} formatValue={count} />
      </ChartFrame>,
    );
    const labels = Array.from(
      screen.getByRole('group', { name: 'Weeks' }).querySelectorAll('g[role="img"] text'),
    );
    expect(labels.length).toBeGreaterThan(0);
    expect(labels.length).toBeLessThan(30);
    expect(screen.getAllByRole('img')).toHaveLength(30);
  });
});

describe('StatTile', () => {
  // A figure takes the largest size at which it fits its tile, and wraps below the smallest (Wille,
  // 2026-12-17: "large numbers popping out of their frames"). jsdom lays nothing out, so the tile is 150px
  // wide and the figure as wide as its size makes it.
  describe('fits its figure to the tile', () => {
    const fitOf = (widths: Readonly<Record<string, number>>) => {
      vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(150);
      vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockImplementation(function (this: HTMLElement) {
        return widths[this.dataset['fit'] ?? ''] ?? 0;
      });
      renderUi(<StatTile label="Value" value="€12,345,678.00" />);
      return screen.getByText('€12,345,678.00').dataset['fit'];
    };
    afterEach(() => {
      vi.restoreAllMocks();
    });

    it('keeps the largest size when the figure fits', () => {
      expect(fitOf({ '2xl': 120 })).toBe('2xl');
    });

    it('steps down until it fits', () => {
      expect(fitOf({ '2xl': 260, xl: 210, lg: 150, md: 130 })).toBe('lg');
    });

    it('wraps when it fits at no size', () => {
      expect(fitOf({ '2xl': 400, xl: 330, lg: 270, md: 240, wrap: 150 })).toBe('wrap');
    });

    it('fits again when the width of its tile changes, and only then', () => {
      // The setup's ResizeObserver does nothing; this one hands its callback to the test, to fire.
      let report: ResizeObserverCallback = () => undefined;
      const disconnect = vi.fn();
      const original = globalThis.ResizeObserver;
      globalThis.ResizeObserver = class {
        constructor(callback: ResizeObserverCallback) {
          report = callback;
        }
        observe() {
          return undefined;
        }
        unobserve() {
          return undefined;
        }
        disconnect() {
          disconnect();
        }
      };
      try {
        let tile = 150;
        vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(() => tile);
        const widths: Readonly<Record<string, number>> = { '2xl': 140, xl: 120, lg: 110, md: 100 };
        const scrollWidth = vi
          .spyOn(HTMLElement.prototype, 'scrollWidth', 'get')
          .mockImplementation(function (this: HTMLElement) {
            return widths[this.dataset['fit'] ?? ''] ?? 0;
          });
        const { unmount } = renderUi(<StatTile label="Value" value="€12,345,678.00" />);
        const figure = screen.getByText('€12,345,678.00');
        expect(figure.dataset['fit']).toBe('2xl');
        const fire = () => {
          act(() => {
            report([], {} as ResizeObserver);
          });
        };

        // The tile narrows: only the smallest size fits.
        tile = 100;
        fire();
        expect(figure.dataset['fit']).toBe('md');

        // Reported again at the same width (the figure's own size changed, say): nothing is measured.
        scrollWidth.mockClear();
        fire();
        expect(scrollWidth).not.toHaveBeenCalled();
        expect(figure.dataset['fit']).toBe('md');

        // The tile widens again: the figure grows back.
        tile = 150;
        fire();
        expect(figure.dataset['fit']).toBe('2xl');

        unmount();
        expect(disconnect).toHaveBeenCalledTimes(1);
      } finally {
        globalThis.ResizeObserver = original;
      }
    });
  });

  it('shows its figure under its label, with its parts', () => {
    renderUi(<StatTile label="Win rate" value="25%" numerator="3" denominator="12" />);
    expect(screen.getByText('Win rate')).toBeInTheDocument();
    expect(screen.getByText('25%')).toBeInTheDocument();
    expect(screen.getByText('3 of 12')).toBeInTheDocument();
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it('leaves the parts out when it has none, and says them in the language', () => {
    renderUi(
      <>
        <StatTile label="Open deals" value="14" />
        <StatTile label="Gewinnquote" value="25 %" numerator="3" denominator="12" />
      </>,
      'de-DE',
    );
    expect(screen.queryByText(/ of /)).not.toBeInTheDocument();
    expect(screen.getByText('3 von 12')).toBeInTheDocument();
  });

  it('is a button named by its content when it opens the deals behind it', async () => {
    const user = userEvent.setup();
    const onSelect = vi.fn();
    renderUi(<StatTile label="Overdue" value="€12,000" numerator="4" denominator="20" onSelect={onSelect} />);
    await user.click(screen.getByRole('button', { name: 'Overdue €12,000 4 of 20' }));
    expect(onSelect).toHaveBeenCalledOnce();
  });
});
