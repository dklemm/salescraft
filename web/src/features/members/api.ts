// The members page's own reads and writes beyond api/queries: removing a member, the people blocked in
// the workspace and letting them back in (docs/SPEC.md R-2.4, R-4.5.34, R-5.1.3).
import { useQuery } from '@tanstack/react-query';

import { useCommand } from '../../api/catalogue';
import { call, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';
import { keys } from '../../api/queries';

export type Blocked = Schemas['BlockedMember'];

export const memberKeys = { blocked: ['members', 'blocked'] as const };

/** The most characters a removal's reason holds (R-4.5.34). */
export const REASON_MAX = 500;

/** The people blocked in the workspace, the latest first (owners and admins only). */
export function useBlocked() {
  const api = useApi();
  return useQuery({
    queryKey: memberKeys.blocked,
    queryFn: async () => (await call(api.GET('/v1/members/blocked'))).blocked,
  });
}

/** Removes a member (in `oidc` mode also blocks them); who is signed in is read again too. */
export function useRemoveMember() {
  return useCommand('/v1/commands/membership.remove', [keys.members, memberKeys.blocked, keys.me]);
}

export function useUnblock() {
  return useCommand('/v1/commands/membership.unblock', [memberKeys.blocked]);
}
