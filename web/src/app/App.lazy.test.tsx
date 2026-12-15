// The app's own wiring of the pages that load on first use (docs/SPEC.md R-5.1.7, app/lazy.tsx): the
// shell stays while a page's chunk loads, placeholders show inside it, and a page whose chunk failed
// loads when the person goes to it again, by its own link too (review web#1, web#2). lazy.test.tsx tests
// lazyPage on its own; here the chunks are App's, and nothing is preloaded.
import { act, render, screen, waitFor, within } from '@testing-library/react';
import type { ComponentType } from 'react';

import { fakeServer, json, LINE_A, me, type FakeServer } from '../test/fakeApi';
import { App } from './App';

/** The downloads of the Deals page's chunk, each settled by the test; and the Pipelines chunk's gate. */
const chunks = vi.hoisted(() => {
  const deals: { resolve: (c: ComponentType) => void; reject: (e: unknown) => void }[] = [];
  let open: () => void = () => undefined;
  const pipelines = new Promise<void>((resolve) => {
    open = resolve;
  });
  return {
    deals,
    pipelines,
    openPipelines: () => {
      open();
    },
  };
});

// /deals is a page whose chunk the test loads by hand; every other route is the app's own.
vi.mock('./routes', async (importOriginal) => {
  const actual = await importOriginal<typeof import('./routes')>();
  const { lazyPage } = await import('./lazy');
  const Deals = lazyPage(
    () =>
      new Promise<ComponentType>((resolve, reject) => {
        chunks.deals.push({ resolve, reject });
      }),
  );
  const ROUTES = [
    ...actual.ROUTES.filter((r) => r.path !== '/deals'),
    { path: '/deals', page: () => <Deals /> },
  ];
  return {
    ...actual,
    ROUTES,
    hasRoute: (path: string, routes = ROUTES) => actual.hasRoute(path, routes),
  };
});

// The Pipelines section's module arrives once the test opens its gate, as a slow chunk would.
vi.mock('../features/settings/Pipelines', async (importOriginal) => {
  await chunks.pipelines;
  return importOriginal();
});

function DealsPage() {
  return <h1>Deals loaded</h1>;
}

function signedIn(): FakeServer {
  return fakeServer({
    'GET /v1/auth/me': json(200, me('owner')),
    'GET /v1/business-lines': json(200, { businessLines: [LINE_A] }),
    'GET /v1/today': json(200, { overdue: [], today: [], dealsWithoutNextActivity: [], rottingDeals: [] }),
    'GET /v1/pipelines': json(200, { pipelines: [] }),
    'GET /v1/people': json(200, { people: [] }),
    'GET /v1/deals': json(200, { deals: [] }),
    'POST /v1/client-errors': json(204),
  });
}

async function clickLink(link: HTMLElement) {
  await act(async () => {
    link.click();
    await Promise.resolve();
  });
}

function open(path: string, s: FakeServer) {
  window.history.replaceState(null, '', path);
  return render(<App api={s.api} locale="en-US" />);
}

describe('App’s lazy pages', () => {
  it('keeps the shell while a page loads, and loads a failed page again from its own link', async () => {
    // React logs the error its boundary caught; that log is expected here.
    const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const s = signedIn();
    open('/deals', s);
    // While the chunk loads: the shell's navigation, and placeholders beside it.
    const sidebar = await screen.findByRole('complementary', { name: 'Workspace' });
    const loading = await within(screen.getByRole('main')).findByRole('status', { name: 'Loading…' });
    expect(loading).toHaveAttribute('aria-busy', 'true');
    expect(within(sidebar).getByRole('link', { name: 'Deals' })).toHaveAttribute('aria-current', 'page');
    await waitFor(() => {
      expect(chunks.deals).toHaveLength(1);
    });

    await act(async () => {
      chunks.deals[0]?.reject(new TypeError('Failed to fetch dynamically imported module'));
      await Promise.resolve();
    });
    expect(await within(screen.getByRole('main')).findByRole('alert')).toHaveTextContent(
      "We can't reach the server. Check your connection and try again.",
    );
    expect(logged).toHaveBeenCalled();

    // The obvious way to try again: the page's own link, at the same path. (Clicked in an awaited act:
    // a page that suspends inside user-event's own act never wakes in jsdom.)
    await clickLink(within(sidebar).getByRole('link', { name: 'Deals' }));
    await waitFor(() => {
      expect(chunks.deals).toHaveLength(2);
    });
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    await act(async () => {
      chunks.deals[1]?.resolve(DealsPage);
      await Promise.resolve();
    });
    expect(await screen.findByRole('heading', { name: 'Deals loaded' })).toBeInTheDocument();
    expect(window.location.pathname).toBe('/deals');
    // No server log saw the failed download, and it could not have been sent without a connection.
    expect(s.to('POST /v1/client-errors')).toEqual([]);
  });

  // Review web-crm#1: a settings section loading for the first time leaves the settings header and the
  // section list on screen, with placeholders in the section's place.
  it('keeps the settings section list while a section loads', async () => {
    open('/settings/lines', signedIn());
    const sections = await screen.findByRole('navigation', { name: 'Settings' });
    await within(screen.getByRole('main')).findByRole('heading', { name: 'Business lines' });
    await clickLink(within(sections).getByRole('link', { name: 'Pipelines' }));
    expect(await screen.findByRole('status', { name: 'Loading…' })).toBeInTheDocument();
    expect(screen.getByRole('navigation', { name: 'Settings' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Settings', level: 1 })).toBeInTheDocument();
    await act(async () => {
      chunks.openPipelines();
      await Promise.resolve();
    });
    await waitFor(() => {
      expect(screen.queryByRole('status', { name: 'Loading…' })).not.toBeInTheDocument();
    });
    expect(
      await within(screen.getByRole('main')).findByRole('heading', { name: 'Pipelines' }),
    ).toBeInTheDocument();
    expect(
      within(screen.getByRole('navigation', { name: 'Settings' })).getByRole('link', { name: 'Pipelines' }),
    ).toHaveAttribute('aria-current', 'page');
  });
});
