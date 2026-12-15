// Pages that load on first use (app/lazy.tsx, task design-system/13): placeholders while the chunk
// loads, the page once it has, and a chunk that cannot be loaded handled like a request that got no
// answer: the network error, no report (no server log saw it either), and a fresh try on the next visit.
import { act, screen, waitFor } from '@testing-library/react';
import { Suspense, type ComponentType } from 'react';

import { fakeServer, json } from '../test/fakeApi';
import { renderWith } from '../test/render';
import { ErrorBoundary } from '../ui/ErrorBoundary';
import { lazyPage, PageLoading } from './lazy';
import { useRouter } from './router';

function Greeting({ name }: { name: string }) {
  return <h1>Hello, {name}</h1>;
}

/** A load the test settles by hand, as a chunk's download would. */
function deferredLoad() {
  const loads: { resolve: (c: ComponentType<{ name: string }>) => void; reject: (e: unknown) => void }[] = [];
  const load = () =>
    new Promise<ComponentType<{ name: string }>>((resolve, reject) => {
      loads.push({ resolve, reject });
    });
  return { load, loads };
}

/**
 * A page inside a boundary and Suspense, keyed as App keys them (by path, reset on every visit). "Again"
 * navigates to the same path (a new visit), as the page's own link does.
 */
function Harness({ Page }: { Page: ComponentType<{ name: string }> }) {
  const { path, visit, navigate } = useRouter();
  return (
    <>
      <button
        onClick={() => {
          navigate(`/page?visit=${String(visit + 1)}`);
        }}
      >
        Again
      </button>
      <ErrorBoundary key={path} resetKey={visit} inside>
        <Suspense fallback={<PageLoading />}>
          <Page name="Ada" />
        </Suspense>
      </ErrorBoundary>
    </>
  );
}

describe('lazyPage', () => {
  it('shows placeholders while the chunk loads, then the page, and loads it only once', async () => {
    const { load, loads } = deferredLoad();
    const Page = lazyPage(load);
    await act(async () => {
      renderWith(<Harness Page={Page} />, fakeServer().api);
      await Promise.resolve();
    });
    const loading = screen.getByRole('status', { name: 'Loading…' });
    expect(loading).toHaveAttribute('aria-busy', 'true');
    expect(loading.querySelectorAll('[data-skeleton]').length).toBeGreaterThan(0);
    await act(async () => {
      loads[0]?.resolve(Greeting);
      await Promise.resolve();
    });
    expect(await screen.findByRole('heading', { name: 'Hello, Ada' })).toBeInTheDocument();
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
    act(() => {
      screen.getByRole('button', { name: 'Again' }).click();
    });
    // Loaded once, it renders at once: no placeholder, no second download.
    expect(screen.getByRole('heading', { name: 'Hello, Ada' })).toBeInTheDocument();
    expect(loads).toHaveLength(1);
  });

  it('fails like a request without an answer when the chunk cannot load, and tries again on the next visit', async () => {
    // React logs the error its boundary caught; that log is expected here.
    const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const s = fakeServer({ 'POST /v1/client-errors': json(204) });
    const { load, loads } = deferredLoad();
    const Page = lazyPage(load);
    await act(async () => {
      renderWith(<Harness Page={Page} />, s.api);
      await Promise.resolve();
    });
    await act(async () => {
      loads[0]?.reject(new TypeError('Failed to fetch dynamically imported module'));
      await Promise.resolve();
    });
    expect(await screen.findByRole('alert')).toHaveTextContent(
      "We can't reach the server. Check your connection and try again.",
    );
    // No server log saw it, and no report would get through without a connection: nothing is sent.
    expect(s.to('POST /v1/client-errors')).toEqual([]);
    expect(logged).toHaveBeenCalled();

    await act(async () => {
      screen.getByRole('button', { name: 'Again' }).click();
      await Promise.resolve();
    });
    await waitFor(() => {
      expect(loads).toHaveLength(2);
    });
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    await act(async () => {
      loads[1]?.resolve(Greeting);
      await Promise.resolve();
    });
    expect(await screen.findByRole('heading', { name: 'Hello, Ada' })).toBeInTheDocument();
    expect(s.to('POST /v1/client-errors')).toEqual([]);
  });

  // Review web-crm#1: a page shown inside another lazy page starts its download beside the outer one's.
  it('starts the download on preload, and renders from that same download', async () => {
    const { load, loads } = deferredLoad();
    const Page = lazyPage(load);
    Page.preload();
    Page.preload();
    expect(loads).toHaveLength(1);
    await act(async () => {
      loads[0]?.resolve(Greeting);
      await Promise.resolve();
    });
    await act(async () => {
      renderWith(<Harness Page={Page} />, fakeServer().api);
      await Promise.resolve();
    });
    expect(screen.getByRole('heading', { name: 'Hello, Ada' })).toBeInTheDocument();
    expect(loads).toHaveLength(1);
  });

  it('tries a failed preload again when the page renders', async () => {
    const { load, loads } = deferredLoad();
    const Page = lazyPage(load);
    Page.preload();
    await act(async () => {
      loads[0]?.reject(new TypeError('Failed to fetch dynamically imported module'));
      await Promise.resolve();
    });
    await act(async () => {
      renderWith(<Harness Page={Page} />, fakeServer().api);
      await Promise.resolve();
    });
    expect(loads).toHaveLength(2);
    await act(async () => {
      loads[1]?.resolve(Greeting);
      await Promise.resolve();
    });
    expect(await screen.findByRole('heading', { name: 'Hello, Ada' })).toBeInTheDocument();
  });
});
