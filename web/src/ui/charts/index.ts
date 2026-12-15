// The charts of the design system (docs/proposals/reports.md §3.5, docs/SPEC.md R-5.1.17): hand-rolled
// SVG on the tokens, each with a table of the same data, keyboard-reachable values, tooltips, and series
// told apart by fill as well as colour, in light and dark.
export { BarList, type BarListProps } from './BarList';
export { ChartFrame, datumTable, type ChartFrameProps, type ChartTable } from './ChartFrame';
export { ColumnChart, type ColumnChartProps, type ColumnLayout } from './ColumnChart';
export { niceTicks } from './scale';
export type { ChartColour, ChartDatum, ChartFill, ChartSeries, FormatValue } from './series';
export { StatTile, type StatTileProps } from './StatTile';
