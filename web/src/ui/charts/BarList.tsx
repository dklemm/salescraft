import { useId } from 'react';

import a11y from '../base/a11y.module.css';
import { cx } from '../base/cx';
import {
  ChartTooltip,
  TooltipScope,
  useCaptionId,
  useItemName,
  useItemValues,
  useRovingFocus,
  useWidth,
} from './behaviour';
import styles from './charts.module.css';
import { HatchDefs, Mark } from './marks';
import { linearScale, plottable } from './scale';
import { domId, valueOf, type ChartDatum, type ChartSeries, type FormatValue } from './series';

/** The height of a bar. */
const BAR = 12;

export interface BarListProps {
  /** A row per datum, in the order given. */
  data: readonly ChartDatum[];
  /** The bar of each row. */
  series: ChartSeries;
  /**
   * A lighter bar behind it, of which the bar is a part (the pipeline's total behind its weighted
   * value; the deals that reached a stage behind those that went on). Best given an `outline` fill.
   */
  behind?: ChartSeries | undefined;
  formatValue: FormatValue;
  /** Makes each row a button (Enter, Space or a click): the deals behind it. */
  onSelect?: ((datum: ChartDatum) => void) | undefined;
}

/**
 * Horizontal bars, one row per datum: its name and value above its bar, an optional lighter bar behind
 * and a note under it (the conversion to the next stage). The longest bar spans the width. The rows are
 * one tab stop (arrow keys between them), each named with its values and showing them in a tooltip.
 * A row that is a button is named by the text it shows and described by its values with their series,
 * so its name contains its visible label (WCAG 2.5.3 Label in Name, axe label-content-name-mismatch).
 */
export function BarList({ data, series, behind, formatValue, onSelect }: BarListProps) {
  const prefix = domId(useId(), 'bars');
  const captionId = useCaptionId();
  const itemName = useItemName();
  const itemValues = useItemValues();
  const roving = useRovingFocus(data.length);
  const [ref, width] = useWidth<HTMLDivElement>();
  const shown = behind ? [series, behind] : [series];
  const max = Math.max(0, ...data.flatMap((d) => shown.map((s) => plottable(valueOf(d, s)))));
  const x = linearScale(max, width);

  return (
    <TooltipScope>
      <div ref={ref} role="group" aria-labelledby={captionId} className={styles['barList']}>
        <HatchDefs prefix={prefix} />
        {data.map((datum, index) => {
          const name = itemName(datum, shown, formatValue);
          const descriptionId = `${prefix}-${String(index)}-values`;
          const select =
            onSelect &&
            (() => {
              onSelect(datum);
            });
          return (
            <ChartTooltip
              key={datum.key}
              datum={datum}
              series={shown}
              format={formatValue}
              prefix={prefix}
              as="div"
            >
              {/* eslint-disable-next-line jsx-a11y/no-static-element-interactions -- the role is 'button' or 'img' by whether rows can be selected, which lint cannot read; the arrow keys move between rows either way */}
              <div
                ref={roving.ref(index)}
                role={select ? 'button' : 'img'}
                tabIndex={roving.tabIndex(index)}
                aria-label={select ? undefined : name}
                aria-describedby={select ? descriptionId : undefined}
                className={cx(styles['row'], select && styles['selectable'])}
                onFocus={() => {
                  roving.onFocus(index);
                }}
                onKeyDown={(event) => {
                  roving.onKeyDown(event, index, select);
                }}
                onClick={select}
              >
                <div className={styles['rowHead']}>
                  <span className={styles['rowLabel']}>{datum.label}</span>{' '}
                  <span className={styles['rowValue']}>
                    {formatValue(valueOf(datum, series), series)}
                    {behind && (
                      <span className={styles['muted']}>
                        {' '}
                        / {formatValue(valueOf(datum, behind), behind)}
                      </span>
                    )}
                  </span>
                </div>
                <svg
                  className={styles['track']}
                  viewBox={`0 0 ${String(width)} ${String(BAR)}`}
                  aria-hidden="true"
                  focusable="false"
                >
                  {behind && (
                    <Mark
                      series={behind}
                      prefix={prefix}
                      x={0.5}
                      y={0.5}
                      width={inset(x(valueOf(datum, behind)))}
                      height={BAR - 1}
                      rx={2}
                    />
                  )}
                  <Mark
                    series={series}
                    prefix={prefix}
                    x={0.5}
                    y={0.5}
                    width={inset(x(valueOf(datum, series)))}
                    height={BAR - 1}
                    rx={2}
                  />
                </svg>
                {datum.note !== undefined && <span className={styles['note']}>{datum.note}</span>}
              </div>
              {select && (
                <span id={descriptionId} className={a11y['visuallyHidden']}>
                  {itemValues(datum, shown, formatValue)}
                </span>
              )}
            </ChartTooltip>
          );
        })}
      </div>
    </TooltipScope>
  );
}

/** A bar's width less its outline, so the stroke stays inside the plot; any value above 0 stays visible. */
function inset(width: number): number {
  return width > 0 ? Math.max(1, width - 1) : 0;
}
