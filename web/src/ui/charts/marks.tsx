import type { SVGProps } from 'react';

import { cx } from '../base/cx';
import styles from './charts.module.css';
import type { ChartColour, ChartSeries } from './series';

export const COLOURS: readonly ChartColour[] = [1, 2, 3, 4];

/** The class that gives an element a chart colour (as `color`, read as currentColor). */
export function colourClass(colour: ChartColour): string | undefined {
  return styles[`chart${String(colour)}`];
}

/** The id of the hatch pattern of a colour within one chart's defs. */
function patternId(prefix: string, colour: ChartColour): string {
  return `${prefix}-hatch-${String(colour)}`;
}

/**
 * The hatch patterns of the four colours, for an SVG's <defs>: diagonal stripes in the colour, the
 * ground left clear so what lies behind shows between them. `prefix` keeps the ids unique per chart.
 */
export function HatchPatterns({ prefix }: { prefix: string }) {
  return (
    <>
      {COLOURS.map((colour) => (
        <pattern
          key={colour}
          id={patternId(prefix, colour)}
          className={colourClass(colour)}
          patternUnits="userSpaceOnUse"
          width={6}
          height={6}
          patternTransform="rotate(45)"
        >
          <rect className={styles['stripe']} x={0} y={0} width={2.5} height={6} />
        </pattern>
      ))}
    </>
  );
}

/** The patterns in an SVG of their own, out of sight, for the bars drawn in other SVGs of the page. */
export function HatchDefs({ prefix }: { prefix: string }) {
  return (
    <svg className={styles['defs']} aria-hidden="true" focusable="false">
      <defs>
        <HatchPatterns prefix={prefix} />
      </defs>
    </svg>
  );
}

type RectProps = Omit<SVGProps<SVGRectElement>, 'fill' | 'className'>;

/**
 * A bar, column or segment of a series: its colour and fill (solid, hatched with the chart's pattern
 * of `prefix`, or outlined). Nothing is drawn for no width or height, so a zero leaves no stray line.
 */
export function Mark({
  series,
  prefix,
  ...rect
}: RectProps & { series: Pick<ChartSeries, 'colour' | 'fill'>; prefix: string }) {
  const width = Number(rect.width ?? 0);
  const height = Number(rect.height ?? 0);
  if (!(width > 0 && height > 0)) return null;
  const hatch = series.fill === 'hatch';
  return (
    <rect
      {...rect}
      className={cx(colourClass(series.colour), styles[series.fill])}
      fill={hatch ? `url(#${patternId(prefix, series.colour)})` : undefined}
    />
  );
}

/** A small sample of a series' colour and fill, for the legend and the tooltips. */
export function Swatch({ series, prefix }: { series: ChartSeries; prefix: string }) {
  return (
    <svg
      className={styles['swatch']}
      width={12}
      height={12}
      viewBox="0 0 12 12"
      aria-hidden="true"
      focusable="false"
    >
      <Mark series={series} prefix={prefix} x={0.5} y={0.5} width={11} height={11} rx={2} />
    </svg>
  );
}
