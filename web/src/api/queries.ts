// The app's reads and writes, as TanStack Query hooks over the generated client. Each write is one
// command of the server (POST /v1/commands/<name>); records it changes are refetched afterwards.
import {
  MutationCache,
  QueryCache,
  QueryClient,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';

import { ApiError, call, sendCommand, type Api, type Me, type Schemas } from './client';
import { useApi } from './context';
import { report, unseenByServer } from './report';

export const keys = {
  me: ['me'] as const,
  members: ['members'] as const,
  businessLines: ['business-lines'] as const,
  /** The lines archived ones included, kept apart so the line switcher shows only lines in use. */
  allBusinessLines: ['business-lines', 'with-archived'] as const,
  invites: ['invites'] as const,
};

/**
 * Retries only what may pass on a second try: not a refusal or a missing record (4xx), nor a report
 * that ran into its statement timeout (503 report_timeout, docs/proposals/reports.md "Limits"), which
 * would time out again on the same data and only cost the database another 10 s and log another error.
 */
export function retry(failures: number, error: unknown): boolean {
  if (error instanceof ApiError && error.status >= 400 && error.status < 500) return false;
  if (error instanceof ApiError && error.code === 'report_timeout') return false;
  return failures < 2;
}

/**
 * The app's data cache. A 401 unauthenticated from any request means the session has ended (it
 * expired, or a password reset elsewhere ended it): no one is signed in from then on, so the app goes
 * to /login (R-5.1.1). A failure no server log has seen is reported (report.ts).
 */
export function createQueryClient(api: Api): QueryClient {
  const onError = (error: unknown) => {
    if (error instanceof ApiError && error.code === 'unauthenticated') {
      signedIn(client, null);
    } else if (unseenByServer(error)) {
      report(api, 'network', error);
    }
  };
  const client: QueryClient = new QueryClient({
    queryCache: new QueryCache({ onError }),
    mutationCache: new MutationCache({ onError }),
    defaultOptions: { queries: { retry } },
  });
  return client;
}

/** Drops every cached answer but who is signed in: none of it may show to the next person. */
function forgetData(client: QueryClient) {
  client.removeQueries({ predicate: (q) => q.queryKey[0] !== keys.me[0] });
}

/** Who is signed in, or null when no one is (401); then nothing of an earlier session stays cached. */
export function useMe() {
  const api = useApi();
  const client = useQueryClient();
  return useQuery({
    queryKey: keys.me,
    queryFn: async (): Promise<Me | null> => {
      try {
        return await call(api.GET('/v1/auth/me'));
      } catch (e) {
        if (e instanceof ApiError && e.code === 'unauthenticated') {
          forgetData(client);
          return null;
        }
        throw e;
      }
    },
    staleTime: 60_000,
  });
}

/**
 * Keeps who signed in (a sign-in, an accepted invite or a set password answers Me), or that no one is.
 * Either way the answers cached for whoever was signed in before are dropped (R-2.6: a reader sees
 * only the lines they may work in, also on a shared browser).
 */
export function signedIn(client: QueryClient, me: Me | null) {
  forgetData(client);
  client.setQueryData(keys.me, me);
}

export function useMembers() {
  const api = useApi();
  return useQuery({
    queryKey: keys.members,
    queryFn: async () => (await call(api.GET('/v1/members'))).members,
  });
}

export function useBusinessLines() {
  const api = useApi();
  return useQuery({
    queryKey: keys.businessLines,
    queryFn: async () => (await call(api.GET('/v1/business-lines'))).businessLines,
  });
}

/**
 * Every business line the reader may see, archived ones too: the members page names the lines in a
 * member's access with it, archived ones included (R-3.2.1).
 */
export function useAllBusinessLines() {
  const api = useApi();
  return useQuery({
    queryKey: keys.allBusinessLines,
    queryFn: async () =>
      (await call(api.GET('/v1/business-lines', { params: { query: { archived: true } } }))).businessLines,
  });
}

/** The open invites (owners and admins only: the members page asks only for them). */
export function useInvites() {
  const api = useApi();
  return useQuery({
    queryKey: keys.invites,
    queryFn: async () => (await call(api.GET('/v1/invites'))).invites,
  });
}

export function useLogin() {
  const api = useApi();
  const client = useQueryClient();
  return useMutation({
    mutationFn: (body: Schemas['LoginInput']) => call(api.POST('/v1/auth/login', { body })),
    onSuccess: (me) => {
      signedIn(client, me);
    },
  });
}

export function useLogout() {
  const api = useApi();
  const client = useQueryClient();
  return useMutation({
    mutationFn: () => call(api.POST('/v1/auth/logout')),
    onSuccess: () => {
      signedIn(client, null);
    },
  });
}

export function useRequestReset() {
  const api = useApi();
  return useMutation({
    mutationFn: (body: Schemas['ResetRequestInput']) =>
      call(api.POST('/v1/auth/password-reset/request', { body })),
  });
}

export function useSetPassword() {
  const api = useApi();
  const client = useQueryClient();
  return useMutation({
    mutationFn: (body: Schemas['SetPasswordInput']) =>
      call(api.POST('/v1/auth/password-reset/confirm', { body })),
    onSuccess: (me) => {
      signedIn(client, me);
    },
  });
}

export function useAcceptInvite() {
  const api = useApi();
  const client = useQueryClient();
  return useMutation({
    mutationFn: (body: Schemas['AcceptInviteInput']) => call(api.POST('/v1/auth/invites/accept', { body })),
    onSuccess: (me) => {
      signedIn(client, me);
    },
  });
}

export function useSetLocale() {
  const api = useApi();
  const client = useQueryClient();
  return useMutation({
    mutationFn: (body: Schemas['SetLocaleInput']) => call(api.POST('/v1/commands/user.set_locale', { body })),
    onSuccess: (user) => {
      client.setQueryData<Me | null>(keys.me, (me) => (me ? { ...me, user } : me));
    },
  });
}

export function useInvite() {
  const api = useApi();
  const client = useQueryClient();
  return useMutation({
    mutationFn: (body: Schemas['InviteCreateInput']) =>
      call(api.POST('/v1/commands/invite.create', { body })),
    onSuccess: () => client.invalidateQueries({ queryKey: keys.invites }),
  });
}

export function useRevokeInvite() {
  const api = useApi();
  const client = useQueryClient();
  return useMutation({
    mutationFn: (invite: Schemas['Invite']) =>
      call(api.POST('/v1/commands/invite.revoke', { body: { inviteId: invite.id } })),
    onSuccess: () => client.invalidateQueries({ queryKey: keys.invites }),
  });
}

/**
 * A member's new role and access, and the member as the editor read them when it opened: its version
 * is the If-Match (R-5.1.3), so a change made by someone else meanwhile is a 409 version_conflict,
 * never overwritten.
 */
export interface MembershipChange {
  read: Schemas['Member'];
  role: Role;
  access: Schemas['Access'];
}

type Role = Schemas['Member']['role'];

/**
 * Changes a member's role and access as one membership.change: both apply, or neither (assumed
 * 2026-12-14, not confirmed). Nothing is sent when neither changed: the mutation's result says whether
 * the command was sent, so the screen confirms only a change that was made. Owners and admins always get
 * all lines. Who is signed in is read again: the change may be their own role.
 */
export function useChangeMembership() {
  const api = useApi();
  const client = useQueryClient();
  return useMutation({
    mutationFn: async ({ read, role, access }: MembershipChange): Promise<boolean> => {
      const lines: Schemas['Access'] = role === 'member' ? access : { allLines: true, businessLines: [] };
      if (role === read.role && sameAccess(lines, read.access)) return false;
      await sendCommand(api, '/v1/commands/membership.change', {
        body: {
          membershipId: read.id,
          role,
          allLines: lines.allLines,
          ...(lines.allLines ? {} : { businessLines: lines.businessLines }),
        },
        version: read.version,
      });
      return true;
    },
    onSettled: () =>
      Promise.all([
        client.invalidateQueries({ queryKey: keys.members }),
        client.invalidateQueries({ queryKey: keys.me }),
      ]),
  });
}

/** Whether two accesses grant the same lines (whatever their order, or repeats). */
export function sameAccess(a: Schemas['Access'], b: Schemas['Access']): boolean {
  if (a.allLines || b.allLines) return a.allLines === b.allLines;
  const x = new Set(a.businessLines);
  const y = new Set(b.businessLines);
  return x.size === y.size && [...x].every((l) => y.has(l));
}
