import { useId } from 'react';

import { cx } from '../base/cx';
import {
  ChartTooltip,
  TooltipScope,
  useCaptionId,
  useCompactFormat,
  useItemName,
  useRovingFocus,
  useWidth,
} from './behaviour';
import styles from './charts.module.css';
import { HatchPatterns, Mark } from './marks';
import { bandLayout, linearScale, niceTicks, plottable, stack } from './scale';
import { domId, valueOf, type ChartDatum, type ChartSeries, type FormatValue } from './series';

/** Room above the plot, below it for the labels, and after it. */
const TOP = 8;
const BOTTOM = 24;
const RIGHT = 4;
/** The narrowest a column's band may get before the chart scrolls sideways. */
export const MIN_BAND = 32;
/** A rough width per character of the 12 px axis text, to keep labels from running into each other. */
const CHAR = 7;

export type ColumnLayout = 'stacked' | 'grouped';

export interface ColumnChartProps {
  /** A column (or group of columns) per datum, in the order given: the buckets of a period. */
  data: readonly ChartDatum[];
  /** The series, stacked bottom to top or grouped left to right in this order. */
  series: readonly ChartSeries[];
  layout?: ColumnLayout;
  formatValue: FormatValue;
  /** The axis' ticks; compact numbers in the reader's locale by default ("1.5M"). */
  formatTick?: ((value: number) => string) | undefined;
  /** Counts: ticks at whole numbers only. */
  integer?: boolean;
  /** The plot's height in pixels; 240 by default. */
  height?: number;
  /** Makes each column a button (Enter, Space or a click): the deals behind it. */
  onSelect?: ((datum: ChartDatum) => void) | undefined;
}

export interface ColumnGeometry {
  /** The SVG's width: the room given, or more when the columns need it (it then scrolls). */
  width: number;
  left: number;
  plotWidth: number;
  plotHeight: number;
  ticks: number[];
  /** Each datum's band and its segments, one per series, in the plot's coordinates (y down). */
  columns: {
    x: number;
    width: number;
    segments: { series: ChartSeries; x: number; y: number; width: number; height: number }[];
  }[];
}

/**
 * Where everything goes: the ticks from the largest stack (or column), the left margin from the
 * longest tick label, a band per datum and the segments in it. Pure, so the tests check that no
 * segment is negative or leaves the plot for any data.
 */
export function columnGeometry({
  data,
  series,
  layout,
  room,
  height,
  integer,
  tickLabel,
}: {
  data: readonly ChartDatum[];
  series: readonly ChartSeries[];
  layout: ColumnLayout;
  room: number;
  height: number;
  integer: boolean;
  tickLabel: (value: number) => string;
}): ColumnGeometry {
  const parts = data.map((d) => series.map((s) => ({ series: s, value: plottable(valueOf(d, s)) })));
  const tallest = Math.max(
    0,
    ...parts.map((column) => {
      const values = column.map((part) => part.value);
      return layout === 'stacked' ? (stack(values).at(-1)?.end ?? 0) : Math.max(0, ...values);
    }),
  );
  const ticks = niceTicks(tallest, { integer });
  const left = Math.max(...ticks.map((tick) => tickLabel(tick).length)) * CHAR + 8;
  const width = Math.max(room, left + RIGHT + data.length * MIN_BAND);
  const plotWidth = Math.max(0, width - left - RIGHT);
  const plotHeight = Math.max(0, height - TOP - BOTTOM);
  const y = linearScale(ticks.at(-1) ?? 1, plotHeight);
  const bands = bandLayout(data.length, plotWidth, 0.3);
  const columns = parts.map((column, index) => {
    const x = left + bands.start(index);
    if (layout === 'stacked') {
      const stacked = stack(column.map((part) => part.value));
      const segments = column.map((part, at) => {
        const { start, end } = stacked[at] ?? { start: 0, end: 0 };
        const top = y(end);
        return {
          series: part.series,
          x,
          y: TOP + plotHeight - top,
          width: bands.bandwidth,
          height: top - y(start),
        };
      });
      return { x, width: bands.bandwidth, segments };
    }
    const inner = bandLayout(series.length, bands.bandwidth, 0.1);
    const segments = column.map((part, at) => ({
      series: part.series,
      x: x + inner.start(at),
      y: TOP + plotHeight - y(part.value),
      width: inner.bandwidth,
      height: y(part.value),
    }));
    return { x, width: bands.bandwidth, segments };
  });
  return { width, left, plotWidth, plotHeight, ticks, columns };
}

/**
 * Vertical columns over buckets, stacked (won and weighted open) or grouped (won beside lost), with
 * a y axis of nice ticks. Below MIN_BAND per column it keeps its width and scrolls sideways. The
 * columns are one tab stop (arrow keys between them), each named with its values and showing them in
 * a tooltip; labels that would collide are thinned out, every column keeps its name.
 */
export function ColumnChart({
  data,
  series,
  layout = 'stacked',
  formatValue,
  formatTick,
  integer = false,
  height = 240,
  onSelect,
}: ColumnChartProps) {
  const prefix = domId(useId(), 'columns');
  const captionId = useCaptionId();
  const itemName = useItemName();
  const compact = useCompactFormat();
  const tickLabel = formatTick ?? compact;
  const roving = useRovingFocus(data.length);
  const [ref, room] = useWidth<HTMLDivElement>();
  const geometry = columnGeometry({ data, series, layout, room, height, integer, tickLabel });
  const { width, left, plotWidth, plotHeight, ticks, columns } = geometry;
  const y = linearScale(ticks.at(-1) ?? 1, plotHeight);
  const step = data.length === 0 ? 0 : plotWidth / data.length;
  const longest = Math.max(0, ...data.map((d) => d.label.length));
  const every = step === 0 ? 1 : Math.max(1, Math.ceil((longest * CHAR + 8) / step));

  return (
    <TooltipScope>
      <div ref={ref} className={styles['scroller']}>
        <svg
          role="group"
          aria-labelledby={captionId}
          className={styles['plot']}
          width={width}
          height={height}
          viewBox={`0 0 ${String(width)} ${String(height)}`}
        >
          <defs>
            <HatchPatterns prefix={prefix} />
          </defs>
          <g aria-hidden="true">
            {ticks.map((tick) => {
              const at = TOP + plotHeight - y(tick);
              return (
                <g key={tick}>
                  <line
                    className={tick === 0 ? styles['baseline'] : styles['grid']}
                    x1={left}
                    x2={left + plotWidth}
                    y1={at}
                    y2={at}
                  />
                  <text
                    className={styles['tick']}
                    x={left - 6}
                    y={at}
                    textAnchor="end"
                    dominantBaseline="middle"
                  >
                    {tickLabel(tick)}
                  </text>
                </g>
              );
            })}
          </g>
          {data.map((datum, index) => {
            const column = columns[index];
            if (!column) return null;
            const select =
              onSelect &&
              (() => {
                onSelect(datum);
              });
            const slot = { x: left + index * step, width: step };
            return (
              <ChartTooltip
                key={datum.key}
                datum={datum}
                series={series}
                format={formatValue}
                prefix={prefix}
                as="g"
              >
                <g
                  ref={roving.ref(index)}
                  role={select ? 'button' : 'img'}
                  tabIndex={roving.tabIndex(index)}
                  aria-label={itemName(datum, series, formatValue)}
                  className={cx(styles['column'], select && styles['selectable'])}
                  onFocus={() => {
                    roving.onFocus(index);
                  }}
                  onKeyDown={(event) => {
                    roving.onKeyDown(event, index, select);
                  }}
                  onClick={select}
                >
                  <rect
                    className={styles['hover']}
                    x={slot.x}
                    y={TOP}
                    width={slot.width}
                    height={plotHeight}
                  />
                  {column.segments.map((segment) => (
                    <Mark
                      key={segment.series.key}
                      series={segment.series}
                      prefix={prefix}
                      x={segment.x}
                      y={segment.y}
                      width={segment.width}
                      height={segment.height}
                    />
                  ))}
                  <rect
                    className={styles['focusRing']}
                    x={slot.x + 1}
                    y={TOP + 1}
                    width={Math.max(0, slot.width - 2)}
                    height={Math.max(0, plotHeight + BOTTOM - 2)}
                    rx={4}
                  />
                  {index % every === 0 && (
                    <text
                      className={styles['tick']}
                      x={column.x + column.width / 2}
                      y={TOP + plotHeight + BOTTOM / 2 + 2}
                      textAnchor="middle"
                      dominantBaseline="middle"
                      aria-hidden="true"
                    >
                      {datum.label}
                    </text>
                  )}
                </g>
              </ChartTooltip>
            );
          })}
        </svg>
      </div>
    </TooltipScope>
  );
}
