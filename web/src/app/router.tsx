// A small router over the History API: a dozen flat routes with path parameters (`/deals/:id`) and
// query strings (`?pipeline=`), navigation, and links that navigate without reloading. A routing
// library was turned down: flat routes with one id do not justify a dependency (docs/proposals/
// crm-core.md §4, E6).
import { createContext, use, useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';

import type { Me } from '../api/client';

interface Router {
  /** The path, without the query string: `/deals/42`. */
  path: string;
  /** The query string, with its `?` when there is one: `?pipeline=7`. */
  search: string;
  /**
   * Counts the navigations: each one (a link, back or forward, a changed query string) shows the page
   * anew, even at the same path. A page whose chunk failed to load tries again on a later one (lazy.tsx).
   */
  visit: number;
  navigate: (to: string, options?: { replace?: boolean }) => void;
}

const RouterContext = createContext<Router | null>(null);

export function RouterProvider({ children }: { children: ReactNode }) {
  const [location, setLocation] = useState(() => ({ ...here(), visit: 0 }));
  useEffect(() => {
    const onPop = () => {
      setLocation(next);
    };
    window.addEventListener('popstate', onPop);
    return () => {
      window.removeEventListener('popstate', onPop);
    };
  }, []);
  const navigate = useCallback((to: string, options?: { replace?: boolean }) => {
    if (options?.replace) window.history.replaceState(null, '', to);
    else window.history.pushState(null, '', to);
    setLocation(next);
  }, []);
  const router = useMemo(
    () => ({ path: location.path, search: location.search, visit: location.visit, navigate }),
    [location, navigate],
  );
  return <RouterContext value={router}>{children}</RouterContext>;
}

function here(): { path: string; search: string } {
  return { path: window.location.pathname, search: window.location.search };
}

/** The location the browser is at now, one navigation after the previous one. */
function next(previous: { visit: number }): { path: string; search: string; visit: number } {
  return { ...here(), visit: previous.visit + 1 };
}

export function useRouter(): Router {
  const router = use(RouterContext);
  if (router === null) throw new Error('useRouter outside RouterProvider');
  return router;
}

/** A route's path parameters by name: `/deals/:id` at `/deals/42` is `{ id: '42' }`. */
export type Params = Readonly<Record<string, string>>;

/**
 * The parameters of a path that matches a pattern, or null when it does not. A pattern is a path whose
 * segments are literal or `:name`; a parameter matches one non-empty segment, decoded. Literal segments
 * match exactly (case matters); a trailing slash is ignored on either side. A segment that is not valid
 * percent-encoding matches nothing.
 */
export function matchPath(pattern: string, path: string): Params | null {
  const want = segments(pattern);
  const got = segments(path);
  if (want.length !== got.length) return null;
  const params: Record<string, string> = {};
  for (const [i, part] of want.entries()) {
    const value = got[i] ?? '';
    if (part.startsWith(':')) {
      if (value === '') return null;
      const decoded = decode(value);
      if (decoded === null) return null;
      params[part.slice(1)] = decoded;
    } else if (part !== value) {
      return null;
    }
  }
  return params;
}

function segments(path: string): string[] {
  const trimmed = path.replace(/^\/+|\/+$/g, '');
  return trimmed === '' ? [] : trimmed.split('/');
}

function decode(segment: string): string | null {
  try {
    return decodeURIComponent(segment);
  } catch {
    return null;
  }
}

/** A path from a pattern and its parameters, each encoded: the inverse of matchPath. */
export function pathOf(pattern: string, params: Params = {}): string {
  return (
    '/' +
    segments(pattern)
      .map((part) => {
        if (!part.startsWith(':')) return part;
        const value = params[part.slice(1)];
        if (value === undefined || value === '') throw new Error(`pathOf: no value for ${part}`);
        return encodeURIComponent(value);
      })
      .join('/')
  );
}

/** What a page is rendered with: who is signed in and the path's parameters. */
export interface PageContext {
  me: Me;
  params: Params;
}

/**
 * A page of the signed-in app at a path pattern. Features declare theirs in `features/<f>/routes.tsx`
 * (app/routes.ts gathers them), so a later screen adds its routes inside its own folder.
 */
export interface RouteDef {
  path: string;
  page: (context: PageContext) => ReactNode;
}

/**
 * A pattern's shape: its segments with every parameter as ":", so `/people/:id` and `/people/:personId`
 * are the same shape (they match the same paths, and the first would hide the second).
 */
export function routeShape(pattern: string): string {
  return `/${segments(pattern)
    .map((s) => (s.startsWith(':') ? ':' : s))
    .join('/')}`;
}

/**
 * The route a path shows, with its parameters: the most specific match wins (a literal segment before
 * a parameter, from the left), so `/deals/new` beats `/deals/:id` whatever the order of the list.
 */
export function resolve(
  routes: readonly RouteDef[],
  path: string,
): { route: RouteDef; params: Params } | null {
  let best: { route: RouteDef; params: Params; rank: string } | null = null;
  for (const route of routes) {
    const params = matchPath(route.path, path);
    if (params === null) continue;
    // One character per segment, literal ("1") above parameter ("0"): compared as strings, the first
    // differing segment from the left decides.
    const rank = segments(route.path)
      .map((s) => (s.startsWith(':') ? '0' : '1'))
      .join('');
    if (best === null || rank > best.rank) best = { route, params, rank };
  }
  return best === null ? null : { route: best.route, params: best.params };
}

/**
 * The query string's parameters and a way to change them: `set` replaces the query string with the
 * given parameters (empty values left out) at the same path, by default without a new history entry,
 * so filters saved in the URL do not fill the back button.
 */
export function useSearchParams(): [
  URLSearchParams,
  (next: Record<string, string | undefined>, options?: { push?: boolean }) => void,
] {
  const { path, search, navigate } = useRouter();
  const params = useMemo(() => new URLSearchParams(search), [search]);
  const set = useCallback(
    (next: Record<string, string | undefined>, options?: { push?: boolean }) => {
      navigate(path + queryString(next), { replace: options?.push !== true });
    },
    [navigate, path],
  );
  return [params, set];
}

/** `?a=1&b=2` from the parameters with a value, or "" when none has one. */
export function queryString(params: Record<string, string | undefined>): string {
  const query = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== '') query.set(key, value);
  }
  const text = query.toString();
  return text === '' ? '' : `?${text}`;
}

/** Navigates as soon as it renders (a redirect). */
export function Navigate({ to }: { to: string }) {
  const { navigate } = useRouter();
  useEffect(() => {
    navigate(to, { replace: true });
  }, [navigate, to]);
  return null;
}

type LinkProps = Omit<React.AnchorHTMLAttributes<HTMLAnchorElement>, 'href'> & { to: string };

/** A link that navigates within the app; a modified click (new tab) is left to the browser. */
export function Link({ to, onClick, children, ...rest }: LinkProps) {
  const { navigate } = useRouter();
  return (
    <a
      {...rest}
      href={to}
      onClick={(e) => {
        onClick?.(e);
        if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
        e.preventDefault();
        navigate(to);
      }}
    >
      {children}
    </a>
  );
}

/**
 * The token of a link from an email (#token=…), read once; the fragment is then dropped from the
 * address bar so the token does not stay in the history.
 */
export function useLinkToken(): string {
  const [token] = useState(() => new URLSearchParams(window.location.hash.slice(1)).get('token') ?? '');
  useEffect(() => {
    if (window.location.hash) {
      window.history.replaceState(null, '', window.location.pathname + window.location.search);
    }
  }, []);
  return token;
}
