// How the workspace signs in (docs/SPEC.md R-4.5.23) and the start of a sign-in with its provider
// (R-4.5.24), as TanStack Query hooks over the generated client. The sign-in page, the accept-invite
// page, Settings › Sign-in, the members page and the user menu all read the one query.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { call, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';

export type SignInMethods = Schemas['SignInMethods'];
export type OidcStart = Schemas['OIDCStartInput'];

export const authKeys = {
  methods: ['auth-methods'] as const,
};

/**
 * How the request's workspace signs in: `{mode, oidc: {displayName}}`, needing no session. `fresh`
 * reads it again on mount even when cached, for a question that must state an outcome depending on it.
 */
export function useSignInMethods({ fresh = false }: { fresh?: boolean } = {}) {
  const api = useApi();
  return useQuery({
    queryKey: authKeys.methods,
    queryFn: () => call(api.GET('/v1/auth/methods')),
    staleTime: 60_000,
    refetchOnMount: fresh ? 'always' : true,
  });
}

/**
 * Leaving the app for the provider. An object, so tests can watch where the browser would go (jsdom
 * cannot navigate away).
 */
export const browser = {
  open(url: string) {
    window.location.assign(url);
  },
};

/**
 * Starts a sign-in, a link or an invite's acceptance with the provider, then sends the browser to it.
 * The mutation stays pending while the browser leaves, so its button stays busy. A refusal reads the
 * methods again: the workspace may have switched its mode meanwhile.
 */
export function useStartOidc() {
  const api = useApi();
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (body: OidcStart) => {
      const { url } = await call(api.POST('/v1/auth/oidc/start', { body }));
      browser.open(url);
      // Never settles: the page is on its way out.
      return new Promise<never>(() => undefined);
    },
    onError: () => client.invalidateQueries({ queryKey: authKeys.methods }),
  });
}
