// Pages load on first use, each feature's screens from chunks of their own, so the app's entry holds
// only the shell, sign-in and the translations (docs/SPEC.md R-5.1.7; Vite warns of any chunk over
// 500 kB, and app/bundle.test.ts fails on one).
import { createElement, use, type ComponentType, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { networkError } from '../api/client';
import { Skeleton } from '../ui/data';
import styles from './lazy.module.css';
import { useRouter } from './router';

/**
 * A page component loaded by `load` (a dynamic import) the first time it renders. Until then it
 * suspends: the router shows PageLoading. A chunk that cannot be loaded fails like a request that got
 * no answer (a network error, which the page's error boundary shows as such). The failure stands for
 * the rest of that visit, so React's own retry of a failed render shows it rather than downloading
 * again; the next navigation (the router's `visit`) tries again.
 */
export function lazyPage<P extends object>(load: () => Promise<ComponentType<P>>): LazyPage<P> {
  const chunk = chunkLoader(load);
  const preload = () => chunk.attempt(PRELOAD).settled;
  preloads.add(preload);
  function LazyPage(props: P) {
    const { visit } = useRouter();
    // Always through `use`, which returns at once once the try has settled: React replays a render that
    // suspended and expects the same calls.
    const attempt = chunk.attempt(visit);
    use(attempt.settled);
    if (attempt.failure !== null) throw attempt.failure;
    return createElement(chunk.loaded() ?? Unreachable, props);
  }
  return Object.assign(LazyPage, {
    preload: () => {
      void preload();
    },
  });
}

/**
 * A lazy page, and a way to start loading its chunk before it renders: for a page shown inside another
 * lazy page (a settings section in the settings page), so both chunks load at once rather than one
 * after the other. A preload that fails is tried again when the page renders.
 */
export type LazyPage<P> = ComponentType<P> & { preload: () => void };

/**
 * The chunk of one page, like React.lazy's cache: what loaded, and the try in progress or failed. A
 * failed try is kept for the visit it was made in and replaced on a later one.
 */
function chunkLoader<P>(load: () => Promise<ComponentType<P>>) {
  let component: ComponentType<P> | null = null;
  let current: Attempt | null = null;
  return {
    loaded: () => component,
    attempt: (visit: number): Attempt => {
      if (current !== null && (current.failure === null || current.visit === visit)) return current;
      const started: Attempt = { visit, failure: null, settled: Promise.resolve() };
      const settled: Settled = load().then(
        (loaded) => {
          component = loaded;
          settled.status = 'fulfilled';
        },
        () => {
          started.failure = networkError();
          settled.status = 'fulfilled';
        },
      );
      started.settled = settled;
      current = started;
      return started;
    },
  };
}

/** The visit a preload counts as: none the router has, so a failed preload is tried again on use. */
const PRELOAD = -1;

const preloads = new Set<() => Promise<void>>();

/**
 * Loads the chunk of every lazy page now, so none of them suspends when it is first shown. For the
 * tests that go to pages through a person's events: React warns of a page that suspends inside one
 * there. A chunk that fails is tried again when its page is shown.
 */
export async function preloadPages(): Promise<void> {
  await Promise.all([...preloads].map((preload) => preload()));
}

/**
 * A promise that says it has settled the way React's `use` reads it (`status`), so a page whose chunk
 * has loaded renders at once instead of suspending for a moment.
 */
type Settled = Promise<void> & { status?: 'fulfilled' };

/** One try at loading a page's chunk: settled once it loaded or failed, never rejected. */
interface Attempt {
  visit: number;
  failure: Error | null;
  settled: Promise<void>;
}

/** Never shown: a page renders past `use` only once its chunk has loaded or failed. */
function Unreachable(): ReactNode {
  throw new Error('lazyPage: rendered before its chunk loaded');
}

/** What a page shows while its chunk loads: the design system's placeholders, announced as busy. */
export function PageLoading() {
  const { t } = useTranslation('common');
  return (
    <div className={styles['loading']} role="status" aria-busy="true" aria-label={t('loading')}>
      <Skeleton shape="heading" width="quarter" />
      <Skeleton width="threeQuarters" />
      <Skeleton width="half" />
      <Skeleton shape="block" />
    </div>
  );
}
