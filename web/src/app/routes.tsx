// The pages of the signed-in app. The shell's own (members) is here; every other feature, Today at `/`
// among them,
// declares its pages in `features/<feature>/routes.tsx` (an exported `routes` list), gathered at build
// time, so a later screen adds its pages inside its own folder (docs/SPEC.md R-5.1.7). Each page loads
// on first use from a chunk of its own (lazyPage), so the entry holds only the shell and sign-in.
import { lazyPage } from './lazy';
import { resolve, routeShape, type RouteDef } from './router';

const Members = lazyPage(() => import('../features/members/Members').then((m) => m.Members));

const core: readonly RouteDef[] = [{ path: '/members', page: ({ me }) => <Members me={me} /> }];

/** The routes of every `features/<feature>/routes.tsx`, in the order of their folders. */
export function featureRoutes(modules: Record<string, { routes?: readonly RouteDef[] }>): RouteDef[] {
  return Object.keys(modules)
    .sort()
    .flatMap((file) => modules[file]?.routes ?? []);
}

const modules = import.meta.glob<{ routes?: readonly RouteDef[] }>('../features/*/routes.tsx', {
  eager: true,
});

/**
 * The shapes declared by more than one route: resolve shows only the first of them, so another
 * feature's page at the same shape could never be reached (a test keeps the app's routes free of them).
 */
export function duplicateRoutes(routes: readonly RouteDef[]): string[] {
  const seen = new Set<string>();
  const twice = new Set<string>();
  for (const route of routes) {
    const shape = routeShape(route.path);
    if (seen.has(shape)) twice.add(shape);
    seen.add(shape);
  }
  return [...twice];
}

/** Every page of the signed-in app. */
export const ROUTES: readonly RouteDef[] = [...core, ...featureRoutes(modules)];

/** Whether the app has a page at the path (the navigation shows only pages that exist). */
export function hasRoute(path: string, routes: readonly RouteDef[] = ROUTES): boolean {
  return resolve(routes, path) !== null;
}
