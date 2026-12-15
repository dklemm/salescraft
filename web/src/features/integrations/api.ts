// Settings › Integrations' reads and writes (docs/SPEC.md R-3.9.1, R-5.1.19) as TanStack Query hooks over
// the generated client: the workspace's capture tokens; and the pure pieces the page shows: a token's
// state, the expiry chosen as a last day on the reader's clock, and the ready `curl` example.
import { useQuery, type QueryKey } from '@tanstack/react-query';

import { call, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';
import { localDay } from '../../i18n/format';
import { isIsoDate } from '../records/CustomFieldInput';

export type CaptureToken = Schemas['CaptureToken'];
export type CreatedCaptureToken = Schemas['CreatedCaptureToken'];

export const integrationKeys = {
  captureTokens: ['capture-tokens'] as const,
};

/** What a capture token command changes: the tokens. */
export const tokenChanges: readonly QueryKey[] = [integrationKeys.captureTokens];

/** The most characters a token's name has (R-3.9.1). */
export const TOKEN_NAME_MAX = 100;

/** The workspace's capture tokens, revoked and expired ones too, newest first (R-3.9.1). */
export function useCaptureTokens() {
  const api = useApi();
  return useQuery({
    queryKey: integrationKeys.captureTokens,
    queryFn: async () => (await call(api.GET('/v1/capture-tokens'))).captureTokens,
  });
}

export type TokenState = 'active' | 'expired' | 'revoked';

/** Whether a token still authenticates at `now`: revoked for good, past its expiry, or in use. */
export function tokenState(token: Pick<CaptureToken, 'revokedAt' | 'expiresAt'>, now: Date): TokenState {
  if (token.revokedAt !== undefined) return 'revoked';
  if (token.expiresAt !== undefined && Date.parse(token.expiresAt) <= now.getTime()) return 'expired';
  return 'active';
}

/**
 * The expiry of a token that works through `day` (YYYY-MM-DD, a real date) on the reader's clock: the
 * start of the next day there, as the API's timestamp (docs/assumptions/inbound.md#a83).
 */
export function expiryOf(day: string): string {
  const [y = 0, m = 1, d = 1] = day.split('-').map(Number);
  const next = new Date(0);
  next.setFullYear(y, m - 1, d + 1);
  next.setHours(0, 0, 0, 0);
  return next.toISOString();
}

/** What is wrong with a last day typed (empty: none), given today on the reader's clock. */
export function dayProblem(typed: string, today: string): 'none' | 'invalid' | 'past' {
  if (typed === '') return 'none';
  if (!isIsoDate(typed)) return 'invalid';
  // YYYY-MM-DD strings compare as the days they name.
  return typed < today ? 'past' : 'none';
}

/** The last day, on the reader's clock, a token with the expiry works on: the inverse of expiryOf. */
export function lastDayOf(expiresAt: string): string {
  return localDay(new Date(Date.parse(expiresAt) - 1));
}

/**
 * A ready `curl` call of capture.submit with the token, into its line, for the workspace at `origin`
 * (docs/assumptions/inbound.md#a84). Shell-quoted in single quotes: neither the token (base64url) nor
 * the line's id (a UUID) holds one.
 */
export function curlExample(origin: string, token: string, businessLineId: string): string {
  const body = JSON.stringify({
    businessLineId,
    person: { email: 'ada@example.com', name: 'Ada Lovelace' },
    attribution: { utmSource: 'newsletter', pageUrl: 'https://example.com/signup' },
  });
  return [
    `curl -X POST '${origin}/v1/commands/capture.submit' \\`,
    `  -H 'Authorization: Bearer ${token}' \\`,
    `  -H 'Content-Type: application/json' \\`,
    `  -H 'Idempotency-Key: form-submission-0001' \\`,
    `  -d '${body}'`,
  ].join('\n');
}
