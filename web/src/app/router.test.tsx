// docs/SPEC.md R-5.1.7: the router's path parameters, query strings and route table, and the app's
// pages found by path (a feature's own routes.tsx included).
import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import fc from 'fast-check';

import { fakeServer, json, LINE_A, me } from '../test/fakeApi';
import { App } from './App';
import { preloadPages } from './lazy';
import {
  Link,
  matchPath,
  Navigate,
  pathOf,
  queryString,
  resolve,
  RouterProvider,
  routeShape,
  useRouter,
  useSearchParams,
  type RouteDef,
} from './router';
import { duplicateRoutes, featureRoutes, hasRoute, ROUTES } from './routes';

const page =
  (name: string): RouteDef['page'] =>
  () =>
    name;

describe('matchPath', () => {
  it('matches literal segments exactly and gives each parameter its decoded segment', () => {
    expect(matchPath('/deals/:id', '/deals/42')).toEqual({ id: '42' });
    expect(matchPath('/deals/:id', '/deals/42/')).toEqual({ id: '42' });
    expect(matchPath('/a/:x/b/:y', '/a/1/b/two%20words')).toEqual({ x: '1', y: 'two words' });
    expect(matchPath('/', '/')).toEqual({});
    expect(matchPath('/deals', '/deals')).toEqual({});
    expect(matchPath('/deals', '/Deals')).toBeNull();
    expect(matchPath('/deals/:id', '/deals')).toBeNull();
    expect(matchPath('/deals/:id', '/deals//')).toBeNull();
    expect(matchPath('/deals/:id', '/deals/1/2')).toBeNull();
    expect(matchPath('/deals/:id', '/people/1')).toBeNull();
    // Not percent-encoding: matches nothing rather than throwing.
    expect(matchPath('/deals/:id', '/deals/%E0%A4%A')).toBeNull();
  });

  it('reads back the parameters of every path built from a pattern (property)', () => {
    const name = fc.stringMatching(/^[a-z]{1,8}$/);
    const value = fc.string({ minLength: 1, maxLength: 20 });
    const segment = fc.oneof(
      fc.record({ literal: fc.stringMatching(/^[a-z0-9-]{1,10}$/) }),
      fc.record({ param: name, value }),
    );
    fc.assert(
      fc.property(fc.array(segment, { maxLength: 5 }), (parts) => {
        const seen = new Set<string>();
        const unique = parts.filter((p) => !('param' in p) || (!seen.has(p.param) && seen.add(p.param)));
        const pattern = '/' + unique.map((p) => ('param' in p ? `:${p.param}` : p.literal)).join('/');
        const params = Object.fromEntries(
          unique.flatMap((p) => ('param' in p ? [[p.param, p.value] as const] : [])),
        );
        expect(matchPath(pattern, pathOf(pattern, params))).toEqual(params);
      }),
    );
  });

  it('builds no path without a value for each parameter', () => {
    expect(pathOf('/people/:id', { id: 'a/b' })).toBe('/people/a%2Fb');
    expect(() => pathOf('/people/:id', {})).toThrow(/:id/);
  });
});

describe('resolve', () => {
  const routes: RouteDef[] = [
    { path: '/deals/:id', page: page('deal') },
    { path: '/deals/new', page: page('new deal') },
    { path: '/deals', page: page('board') },
    { path: '/:anything/new', page: page('anything new') },
  ];

  it('takes the most specific match, whatever the order of the list', () => {
    expect(resolve(routes, '/deals/new')?.route.path).toBe('/deals/new');
    expect(resolve([...routes].reverse(), '/deals/new')?.route.path).toBe('/deals/new');
    expect(resolve(routes, '/deals/7')).toEqual({ route: routes[0], params: { id: '7' } });
    expect(resolve(routes, '/people/new')?.params).toEqual({ anything: 'people' });
    expect(resolve(routes, '/nowhere')).toBeNull();
  });

  it('gathers the routes of the features and knows the pages that exist', () => {
    const settings = [{ path: '/settings', page: page('settings') }];
    const deals = [{ path: '/deals', page: page('deals') }];
    expect(
      featureRoutes({
        './b/routes.tsx': { routes: deals },
        './a/routes.tsx': { routes: settings },
        './c/routes.tsx': {},
      }),
    ).toEqual([...settings, ...deals]);
    expect(hasRoute('/settings/lines')).toBe(true);
    expect(hasRoute('/members')).toBe(true);
    expect(hasRoute('/no-such-page')).toBe(false);
    expect(ROUTES.map((r) => r.path)).toEqual(
      expect.arrayContaining(['/', '/members', '/settings/pipelines']),
    );
  });
});

describe('route shapes', () => {
  it('gives patterns that match the same paths one shape', () => {
    expect(routeShape('/people/:id')).toBe(routeShape('/people/:personId/'));
    expect(routeShape('/people/new')).not.toBe(routeShape('/people/:id'));
    expect(routeShape('/')).toBe('/');
  });

  it('finds two features declaring the same page, and the app has none', () => {
    expect(
      duplicateRoutes([
        { path: '/people/:id', page: page('a') },
        { path: '/people/:personId', page: page('b') },
        { path: '/people/new', page: page('c') },
        { path: '/members', page: page('d') },
      ]),
    ).toEqual(['/people/:']);
    expect(duplicateRoutes(ROUTES)).toEqual([]);
  });
});

describe('queryString', () => {
  it('keeps only the parameters with a value', () => {
    expect(queryString({ a: '1', b: undefined, c: '', d: 'x y' })).toBe('?a=1&d=x+y');
    expect(queryString({})).toBe('');
  });
});

function Where() {
  const { path, search } = useRouter();
  const [params, setParams] = useSearchParams();
  return (
    <>
      <p>
        at {path}
        {search}
      </p>
      <p>line {params.get('line') ?? 'none'}</p>
      <Link to="/deals/42?view=list">deal 42</Link>
      <button
        type="button"
        onClick={() => {
          setParams({ line: 'b', empty: '' });
        }}
      >
        filter
      </button>
      <button
        type="button"
        onClick={() => {
          setParams({ line: 'c' }, { push: true });
        }}
      >
        push
      </button>
    </>
  );
}

describe('RouterProvider', () => {
  it('knows the path and the query string, and follows links, query changes and the back button', async () => {
    const user = userEvent.setup();
    window.history.replaceState(null, '', '/settings/pipelines?line=a');
    render(
      <RouterProvider>
        <Where />
      </RouterProvider>,
    );
    expect(screen.getByText('at /settings/pipelines?line=a')).toBeInTheDocument();
    expect(screen.getByText('line a')).toBeInTheDocument();

    const before = window.history.length;
    await user.click(screen.getByRole('button', { name: 'filter' }));
    expect(screen.getByText('at /settings/pipelines?line=b')).toBeInTheDocument();
    // A filter replaces the entry: the back button is not filled with filters.
    expect(window.history.length).toBe(before);
    await user.click(screen.getByRole('button', { name: 'push' }));
    expect(window.location.search).toBe('?line=c');
    expect(window.history.length).toBe(before + 1);

    await user.click(screen.getByRole('link', { name: 'deal 42' }));
    expect(screen.getByText('at /deals/42?view=list')).toBeInTheDocument();
    act(() => {
      window.history.back();
    });
    await waitFor(() => {
      expect(screen.getByText('at /settings/pipelines?line=c')).toBeInTheDocument();
    });
  });

  it('leaves a modified click to the browser', () => {
    render(
      <RouterProvider>
        <Where />
      </RouterProvider>,
    );
    const link = screen.getByRole('link', { name: 'deal 42' });
    expect(link).toHaveAttribute('href', '/deals/42?view=list');
    link.addEventListener('click', (e) => {
      e.preventDefault(); // jsdom would otherwise try to navigate
    });
    act(() => {
      link.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, ctrlKey: true }));
    });
    expect(window.location.pathname).toBe('/');
  });

  it('redirects with Navigate, replacing the entry', async () => {
    window.history.replaceState(null, '', '/old');
    render(
      <RouterProvider>
        <Navigate to="/new?x=1" />
        <Where />
      </RouterProvider>,
    );
    await waitFor(() => {
      expect(screen.getByText('at /new?x=1')).toBeInTheDocument();
    });
  });

  it('refuses to be used outside the provider', () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined);
    expect(() => render(<Where />)).toThrow(/outside RouterProvider/);
  });
});

describe('App routes', () => {
  // The pages load on first use (app/lazy.tsx): loaded beforehand, for the tests that click through.
  beforeAll(preloadPages);

  function server() {
    return fakeServer({
      'GET /v1/auth/me': json(200, me()),
      'GET /v1/business-lines': json(200, { businessLines: [LINE_A] }),
      'GET /v1/currencies': json(200, { currencies: [{ code: 'EUR', exponent: 2 }] }),
      'GET /v1/pipelines': json(200, { pipelines: [] }),
      'GET /v1/members': json(200, { members: [] }),
      'GET /v1/invites': json(200, { invites: [] }),
    });
  }

  it('opens the first settings section at /settings', async () => {
    window.history.replaceState(null, '', '/settings');
    render(<App api={server().api} locale="en-US" />);
    expect(await screen.findByRole('heading', { level: 2, name: 'Business lines' })).toBeInTheDocument();
    expect(window.location.pathname).toBe('/settings/lines');
  });

  it('shows a page of a feature by its path, with the query string', async () => {
    window.history.replaceState(null, '', `/settings/pipelines?line=${LINE_A.id}`);
    render(<App api={server().api} locale="en-US" />);
    expect(
      await screen.findByRole('heading', { name: 'Consulting has no pipeline yet' }),
    ).toBeInTheDocument();
  });

  it('says a path it does not have is not found', async () => {
    window.history.replaceState(null, '', '/settings/nothing-here');
    render(<App api={server().api} locale="en-US" />);
    expect(await screen.findByText('Page not found')).toBeInTheDocument();
  });
});
