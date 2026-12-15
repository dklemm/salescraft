import { useId, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { Button } from '../base/Button';
import { Table, type Column } from '../data/Table';
import { CaptionContext } from './behaviour';
import styles from './charts.module.css';
import { HatchDefs, Swatch } from './marks';
import { domId, valueOf, type ChartDatum, type ChartSeries, type FormatValue } from './series';

/** The same data as the chart, as rows of a table (WCAG 1.1.1). */
export interface ChartTable<Row> {
  columns: readonly Column<Row>[];
  rows: readonly Row[];
  rowKey: (row: Row) => string;
}

/**
 * The table of a BarList's or a ColumnChart's data: the datum's name under `labelHeader`, then each
 * series' value, then the notes when any datum has one under `noteHeader`.
 */
export function datumTable({
  data,
  series,
  formatValue,
  labelHeader,
  noteHeader,
}: {
  data: readonly ChartDatum[];
  series: readonly ChartSeries[];
  formatValue: FormatValue;
  labelHeader: string;
  noteHeader?: string | undefined;
}): ChartTable<ChartDatum> {
  const columns: Column<ChartDatum>[] = [
    { key: 'label', header: labelHeader, cell: (d) => d.label },
    ...series.map((s) => ({
      key: `series:${s.key}`,
      header: s.label,
      numeric: true,
      cell: (d: ChartDatum) => formatValue(valueOf(d, s), s),
    })),
  ];
  if (noteHeader !== undefined && data.some((d) => d.note !== undefined)) {
    columns.push({ key: 'note', header: noteHeader, cell: (d) => d.note ?? '' });
  }
  return { columns, rows: data, rowKey: (d) => d.key };
}

export interface ChartFrameProps<Row> {
  /** The chart's caption: names the figure, its chart and its table. */
  title: string;
  /** The series the legend shows (none: no legend). */
  series?: readonly ChartSeries[] | undefined;
  /** The same data as a table, shown in place of the chart on "Show as table". */
  table: ChartTable<Row>;
  /** The chart: a BarList or a ColumnChart, named by the caption. */
  children: ReactNode;
}

/**
 * A chart in a <figure>: its caption, its legend (each series' swatch and name), the chart and a
 * "Show as table" toggle that puts the same data in a real table in its place.
 */
export function ChartFrame<Row>({ title, series = [], table, children }: ChartFrameProps<Row>) {
  const { t } = useTranslation('common');
  const id = useId();
  const captionId = domId(id, 'caption');
  const prefix = domId(id, 'legend');
  const [asTable, setAsTable] = useState(false);
  return (
    <figure className={styles['frame']} aria-labelledby={captionId}>
      <div className={styles['head']}>
        <figcaption id={captionId} className={styles['caption']}>
          {title}
        </figcaption>
        <Button
          size="sm"
          variant="ghost"
          onClick={() => {
            setAsTable(!asTable);
          }}
        >
          {asTable ? t('ui.charts.showChart') : t('ui.charts.showTable')}
        </Button>
      </div>
      {series.length > 0 && !asTable && <HatchDefs prefix={prefix} />}
      {asTable ? (
        <Table caption={title} columns={table.columns} rows={table.rows} rowKey={table.rowKey} />
      ) : (
        <>
          {series.length > 0 && (
            <ul className={styles['legend']} aria-label={t('ui.charts.legend')}>
              {series.map((s) => (
                <li key={s.key} className={styles['legendItem']}>
                  <Swatch series={s} prefix={prefix} />
                  {s.label}
                </li>
              ))}
            </ul>
          )}
          <CaptionContext.Provider value={captionId}>{children}</CaptionContext.Provider>
        </>
      )}
    </figure>
  );
}
