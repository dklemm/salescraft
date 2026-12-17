import * as TooltipPrimitive from '@radix-ui/react-tooltip';
import {
  createContext,
  useCallback,
  useContext,
  useLayoutEffect,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
  type RefObject,
} from 'react';
import { useTranslation } from 'react-i18next';

import { useLocale } from '../../i18n/useLocale';
import floating from '../overlay/Floating.module.css';
import styles from './charts.module.css';
import { Swatch } from './marks';
import { valueOf, type ChartDatum, type ChartSeries, type FormatValue } from './series';

/** The width a chart is drawn at before it is measured (and where nothing measures: tests). */
export const FALLBACK_WIDTH = 600;

/**
 * The width of an element in CSS pixels, kept up to date by a ResizeObserver, so a chart's viewBox
 * matches the room it has and its text and stripes are never stretched.
 */
export function useWidth<E extends Element>(): [RefObject<E | null>, number] {
  const ref = useRef<E>(null);
  const [width, setWidth] = useState(FALLBACK_WIDTH);
  useLayoutEffect(() => {
    const element = ref.current;
    if (!element) return undefined;
    const take = (measured: number) => {
      if (measured > 0) setWidth(Math.floor(measured));
    };
    take(element.getBoundingClientRect().width);
    const observer = new ResizeObserver((entries) => {
      for (const entry of entries) take(entry.contentRect.width);
    });
    observer.observe(element);
    return () => {
      observer.disconnect();
    };
  }, []);
  return [ref, width];
}

/**
 * One tab stop for a chart's bars or columns: the arrow keys move between them (Home and End to the
 * first and last), Enter and Space select the focused one when the chart is selectable.
 */
export function useRovingFocus(count: number) {
  const [active, setActive] = useState(0);
  const items = useRef<(HTMLElement | SVGElement | null)[]>([]);
  const current = Math.min(active, Math.max(0, count - 1));
  const move = useCallback(
    (to: number) => {
      const next = Math.min(Math.max(0, to), count - 1);
      setActive(next);
      items.current[next]?.focus();
    },
    [count],
  );
  const onKeyDown = (event: KeyboardEvent, index: number, select?: () => void) => {
    const target: Partial<Record<string, number>> = {
      ArrowRight: index + 1,
      ArrowDown: index + 1,
      ArrowLeft: index - 1,
      ArrowUp: index - 1,
      Home: 0,
      End: count - 1,
    };
    const to = target[event.key];
    if (to !== undefined) {
      event.preventDefault();
      move(to);
    } else if (select && (event.key === 'Enter' || event.key === ' ')) {
      event.preventDefault();
      select();
    }
  };
  return {
    tabIndex: (index: number) => (index === current ? 0 : -1),
    ref: (index: number) => (element: HTMLElement | SVGElement | null) => {
      items.current[index] = element;
    },
    onFocus: (index: number) => {
      setActive(index);
    },
    onKeyDown,
  };
}

/** The id of the caption naming the chart, from the ChartFrame around it. */
export const CaptionContext = createContext<string | undefined>(undefined);

export function useCaptionId(): string | undefined {
  return useContext(CaptionContext);
}

/**
 * A bar's or a column's values with their series, for screen readers ("Weighted: €12,000, Total:
 * €40,000"): what describes a row that is a button, whose name is the text it shows (R-5.1.17).
 */
export function useItemValues(): (
  datum: ChartDatum,
  series: readonly ChartSeries[],
  format: FormatValue,
) => string {
  const { t } = useTranslation('common');
  const { locale } = useLocale();
  return (datum, series, format) => {
    const parts = series.map((s) =>
      t('ui.charts.value', { series: s.label, value: format(valueOf(datum, s), s) }),
    );
    return new Intl.ListFormat(locale, { type: 'unit', style: 'short' }).format(parts);
  };
}

/**
 * What a bar or a column is called for screen readers: its name, each series' value and its note
 * ("Qualified: Weighted: €12,000, Total: €40,000").
 */
export function useItemName(): (
  datum: ChartDatum,
  series: readonly ChartSeries[],
  format: FormatValue,
) => string {
  const { t } = useTranslation('common');
  const itemValues = useItemValues();
  return (datum, series, format) => {
    const name = t('ui.charts.item', { label: datum.label, values: itemValues(datum, series, format) });
    return datum.note === undefined ? name : `${name}. ${datum.note}`;
  };
}

/** Axis ticks in the locale's compact notation ("1.5M", "1,5 Mio."). */
export function useCompactFormat(): (value: number) => string {
  const { locale } = useLocale();
  const format = new Intl.NumberFormat(locale, { notation: 'compact', maximumFractionDigits: 1 });
  return (value) => format.format(value);
}

/** The tooltips of a chart's bars: shown at once on focus, after a short pause on hover. */
export function TooltipScope({ children }: { children: ReactNode }) {
  return <TooltipPrimitive.Provider delayDuration={150}>{children}</TooltipPrimitive.Provider>;
}

/**
 * A bar's or a column's tooltip: its name and each series' value with its swatch. It shows on hover
 * and keyboard focus, stays while the pointer is on it and closes on Escape (WCAG 1.4.13). It repeats
 * what the bar's accessible name already says, so it is anchored to a wrapper (`as`, a <div> or an SVG
 * <g>) around the focusable bar: the bar is not described a second time.
 */
export function ChartTooltip({
  datum,
  series,
  format,
  prefix,
  as,
  className,
  children,
}: {
  datum: ChartDatum;
  series: readonly ChartSeries[];
  format: FormatValue;
  prefix: string;
  as: 'div' | 'g';
  className?: string | undefined;
  children: ReactNode;
}) {
  const { t } = useTranslation('common');
  return (
    <TooltipPrimitive.Root>
      <TooltipPrimitive.Trigger asChild>
        {as === 'g' ? <g className={className}>{children}</g> : <div className={className}>{children}</div>}
      </TooltipPrimitive.Trigger>
      <TooltipPrimitive.Portal>
        <TooltipPrimitive.Content
          className={`${floating['tooltip'] ?? ''} ${floating['tooltipRaised'] ?? ''}`}
          side="top"
          sideOffset={6}
          collisionPadding={8}
        >
          <span className={styles['tipTitle']}>{datum.label}</span>
          {series.map((s) => (
            <span key={s.key} className={styles['tipLine']}>
              <Swatch series={s} prefix={prefix} />
              {t('ui.charts.value', { series: s.label, value: format(valueOf(datum, s), s) })}
            </span>
          ))}
          {datum.note !== undefined && <span className={styles['tipLine']}>{datum.note}</span>}
        </TooltipPrimitive.Content>
      </TooltipPrimitive.Portal>
    </TooltipPrimitive.Root>
  );
}
