// Back to the consent page after sign-in (docs/SPEC.md R-5.1.22): an MCP client sends the browser to
// `/connect#request=<id>`; signed out, the app goes to sign-in, which ends at `/`; from there the app
// returns to the page it was asked for. Only the consent page is remembered, only in this tab, and only
// for as long as its request can be answered, so nothing else can use it to send a person elsewhere.

const KEY = 'crm.returnTo';

/** How long a remembered page is returned to: a connection request's lifetime (R-3.13.14). */
export const RETURN_LIFETIME_MS = 10 * 60 * 1000;

/** The pages returned to after sign-in. */
const RETURNABLE = ['/connect'];

/** The fragments a returnable page is remembered with: the consent page's own. */
const FRAGMENT = /^#(request=[0-9a-fA-F-]{36}|error=[a-z_]{1,64})?$/;

/** The page and fragment to return to, if the app may return to it at all. */
export function returnable(path: string, hash: string): string | null {
  if (!RETURNABLE.includes(path) || !FRAGMENT.test(hash === '' ? '#' : hash)) return null;
  return path + hash;
}

/** Remembers the page a signed-out person asked for, if it is one to return to after sign-in. */
export function rememberReturn(
  path: string,
  hash: string,
  now = Date.now(),
  store: Storage = sessionStorage,
) {
  const to = returnable(path, hash);
  if (to === null) return;
  try {
    store.setItem(KEY, JSON.stringify({ to, at: now }));
  } catch {
    // Storage refused (private mode, full): the person goes back to the client and starts again.
  }
}

/** The page to return to after sign-in, read once: null when there is none, it is stale or no longer one to return to. */
export function takeReturn(now = Date.now(), store: Storage = sessionStorage): string | null {
  let raw: string | null;
  try {
    raw = store.getItem(KEY);
    store.removeItem(KEY);
  } catch {
    return null;
  }
  if (raw === null) return null;
  try {
    const saved: unknown = JSON.parse(raw);
    if (typeof saved !== 'object' || saved === null || !('to' in saved) || !('at' in saved)) return null;
    const { to, at } = saved;
    if (typeof to !== 'string' || typeof at !== 'number' || now - at > RETURN_LIFETIME_MS || now < at)
      return null;
    const hashAt = to.indexOf('#');
    const path = hashAt < 0 ? to : to.slice(0, hashAt);
    const hash = hashAt < 0 ? '' : to.slice(hashAt);
    return returnable(path, hash);
  } catch {
    return null;
  }
}

/** Whether a page is remembered to return to (read only; takeReturn reads and forgets it). */
export function hasReturn(store: Storage = sessionStorage): boolean {
  try {
    return store.getItem(KEY) !== null;
  } catch {
    return false;
  }
}
