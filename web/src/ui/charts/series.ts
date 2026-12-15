// What the charts draw: data (a label and a value per series) and series (a name, a colour and a fill).

/** The four chart colours (charts.module.css `.chart1` … `.chart4`, checked at 3:1 in both themes). */
export type ChartColour = 1 | 2 | 3 | 4;

/**
 * How a series is filled, so series differ by more than colour (WCAG 1.4.1): solid; hatched (diagonal
 * stripes in its colour, outlined: weighted values, lost deals); or outlined (a pale fill outlined in its
 * colour: what another series is part of, drawn behind it).
 */
export type ChartFill = 'solid' | 'hatch' | 'outline';

export interface ChartSeries {
  /** The key of its values in each datum. */
  key: string;
  /** Its name, in the legend, the tooltips, the accessible names and the table's heading. */
  label: string;
  colour: ChartColour;
  fill: ChartFill;
}

export interface ChartDatum {
  /** Stable and unique within the chart (a stage's id, a bucket's start). */
  key: string;
  /** A bar's or a column's name ("Qualified", "Q1 2027"). */
  label: string;
  /** The value of each series, by the series' key; a missing value counts as 0. */
  values: Readonly<Partial<Record<string, number>>>;
  /** A line shown with it (the conversion to the next stage of a funnel). */
  note?: string | undefined;
}

/** Formats a value of a series for people (money with its currency, a count, a percentage). */
export type FormatValue = (value: number, series: ChartSeries) => string;

/** A datum's value of a series; 0 when it has none. */
export function valueOf(datum: ChartDatum, series: ChartSeries): number {
  return datum.values[series.key] ?? 0;
}

/** A DOM id made from React's useId, usable in url(#…) references (letters, digits and dashes only). */
export function domId(reactId: string, suffix: string): string {
  return `${reactId.replace(/[^A-Za-z0-9-]/g, '')}-${suffix}`;
}
