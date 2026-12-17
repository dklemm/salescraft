import { useLayoutEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';

import styles from './charts.module.css';

/** The figure's sizes, largest first: it takes the largest at which it fits its tile, and wraps below the last. */
const FITS = ['2xl', 'xl', 'lg', 'md', 'wrap'] as const;

/**
 * Fits the figure to its tile: tries its sizes from the largest and keeps the first at which it is no
 * wider than the tile (its `data-fit`), again when the figure or the tile's width changes. A large
 * amount in a narrow tile would otherwise run past the tile's edge. It fits again once the fonts
 * have loaded, as they change the figure's width. It sets the attribute on the
 * element itself, before the browser paints, so fitting re-renders nothing.
 */
function useFit(value: string) {
  const ref = useRef<HTMLSpanElement>(null);
  useLayoutEffect(() => {
    const element = ref.current;
    if (!element) return undefined;
    const fit = () => {
      for (const size of FITS) {
        element.dataset['fit'] = size;
        if (element.scrollWidth <= element.clientWidth) return;
      }
    };
    fit();
    // Measured before the app's font has loaded, a figure is as wide as the fallback font makes it.
    let live = true;
    // jsdom has no FontFaceSet.
    if ('fonts' in document) {
      void document.fonts.ready.then(() => {
        if (live) fit();
      });
    }
    if (typeof ResizeObserver !== 'function') {
      return () => {
        live = false;
      };
    }
    // The figure is as wide as the tile whatever its size, so only a change of the tile's width refits it.
    let width = element.clientWidth;
    const observer = new ResizeObserver(() => {
      if (element.clientWidth === width) return;
      width = element.clientWidth;
      fit();
    });
    observer.observe(element);
    return () => {
      live = false;
      observer.disconnect();
    };
  }, [value]);
  return ref;
}

export interface StatTileProps {
  /** What the figure is ("Win rate", "Open deals"). */
  label: string;
  /** The figure, formatted ("42%", "€120,000"). */
  value: string;
  /** Its parts, formatted, where it has them: shown as "12 of 40" (a rate's won and closed deals). */
  numerator?: string | undefined;
  denominator?: string | undefined;
  /** Makes the tile a button (the deals behind the figure). */
  onSelect?: (() => void) | undefined;
}

/**
 * One figure under its label, with its numerator and denominator where it has them. In a grid of
 * tiles (a subgrid of three rows), the labels, figures and parts of a row of tiles line up, however
 * many lines a label takes; the figure shrinks to fit its tile (useFit).
 */
export function StatTile({ label, value, numerator, denominator, onSelect }: StatTileProps) {
  const { t } = useTranslation('common');
  const ref = useFit(value);
  const content = (
    <>
      {/* The spaces keep the words of the button's name apart; the flex layout ignores them. */}
      <span className={styles['tileLabel']}>{label}</span>{' '}
      <span ref={ref} className={styles['tileValue']}>
        {value}
      </span>{' '}
      {numerator !== undefined && denominator !== undefined && (
        <span className={styles['tileDetail']}>{t('ui.charts.ofTotal', { numerator, denominator })}</span>
      )}
    </>
  );
  return onSelect ? (
    <button type="button" className={styles['tile']} onClick={onSelect}>
      {content}
    </button>
  ) : (
    <div className={styles['tile']}>{content}</div>
  );
}
