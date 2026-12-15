import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { renderHook, waitFor } from '@testing-library/react';
import fc from 'fast-check';
import type { ReactNode } from 'react';

import { fakeServer, json, LINE_A, me, problem } from '../test/fakeApi';
import { ApiError, networkError, type Schemas } from './client';
import { ApiProvider } from './context';
import { createQueryClient, keys, retry, sameAccess, signedIn, useMe } from './queries';

describe('retry', () => {
  it.each([
    ['a refusal (403)', new ApiError(403, 'forbidden'), 0, false],
    ['a conflict (409)', new ApiError(409, 'version_conflict'), 0, false],
    ['a server failure, first try', new ApiError(500, 'internal'), 0, true],
    ['a server failure, second try', new ApiError(500, 'internal'), 1, true],
    ['a server failure, third try', new ApiError(500, 'internal'), 2, false],
    ['a report timeout (503)', new ApiError(503, 'report_timeout'), 0, false],
    ['no answer', networkError(), 0, true],
    ['a proxy error page', networkError(502), 1, true],
    ['anything else', new Error('x'), 0, true],
  ])('%s: %s', (_, error, failures, want) => {
    expect(retry(failures, error)).toBe(want);
  });
});

type Access = Schemas['Access'];
const id: fc.Arbitrary<string> = fc.constantFrom('a', 'b', 'c', 'd', 'e');
const chosen: fc.Arbitrary<Access> = fc
  .array(id, { minLength: 1 })
  .map((businessLines) => ({ allLines: false, businessLines }));
const access: fc.Arbitrary<Access> = fc.oneof(
  chosen,
  fc.constant<Access>({ allLines: true, businessLines: [] }),
);

describe('sameAccess', () => {
  it('is symmetric', () => {
    fc.assert(
      fc.property(access, access, (a, b) => {
        expect(sameAccess(a, b)).toBe(sameAccess(b, a));
      }),
    );
  });

  it('ignores order and repeats', () => {
    fc.assert(
      fc.property(chosen, fc.nat(), (a, seed) => {
        const shuffled = [...a.businessLines, ...a.businessLines.slice(0, seed % 3)].sort(() =>
          seed % 2 ? 1 : -1,
        );
        expect(sameAccess(a, { allLines: false, businessLines: shuffled })).toBe(true);
      }),
    );
  });

  it('differs once a line is added', () => {
    fc.assert(
      fc.property(chosen, fc.constantFrom('x', 'y'), (a, extra) => {
        expect(sameAccess(a, { allLines: false, businessLines: [...a.businessLines, extra] })).toBe(false);
      }),
    );
  });

  it('never takes all lines for chosen ones', () => {
    fc.assert(
      fc.property(chosen, (a) => {
        expect(sameAccess(a, { allLines: true, businessLines: [] })).toBe(false);
      }),
    );
  });

  // Regression: duplicates in one side only made it asymmetric.
  it('treats repeated ids as one', () => {
    const ab = { allLines: false, businessLines: ['a', 'b'] };
    const aa = { allLines: false, businessLines: ['a', 'a'] };
    expect(sameAccess(ab, aa)).toBe(false);
    expect(sameAccess(aa, ab)).toBe(false);
  });
});

// R-2.6: nothing cached for one person shows to the next who signs in on the same browser.
describe('the cache across sessions', () => {
  function seeded(): QueryClient {
    const client = new QueryClient();
    client.setQueryData(keys.me, me('admin'));
    client.setQueryData(keys.businessLines, [LINE_A]);
    client.setQueryData(keys.members, []);
    return client;
  }

  it('is dropped when someone signs in', () => {
    const client = seeded();
    signedIn(client, me('member', { id: 'user-mia' }));
    expect(client.getQueryData(keys.businessLines)).toBeUndefined();
    expect(client.getQueryData(keys.members)).toBeUndefined();
    expect(client.getQueryData<{ user: { id: string } }>(keys.me)?.user.id).toBe('user-mia');
  });

  it('is dropped when the session turns out to have ended', async () => {
    const client = seeded();
    const s = fakeServer({ 'GET /v1/auth/me': problem(401, 'unauthenticated') });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <ApiProvider api={s.api}>
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      </ApiProvider>
    );
    void client.invalidateQueries({ queryKey: keys.me });
    const { result } = renderHook(() => useMe(), { wrapper });
    await waitFor(() => {
      expect(result.current.data).toBeNull();
    });
    expect(client.getQueryData(keys.businessLines)).toBeUndefined();
  });
});

describe('createQueryClient', () => {
  it('signs out on a 401 from any request', async () => {
    const s = fakeServer();
    const client = createQueryClient(s.api);
    client.setQueryData(keys.me, me());
    client.setQueryData(keys.members, []);
    await client
      .query({
        queryKey: ['x'],
        queryFn: () => Promise.reject(new ApiError(401, 'unauthenticated')),
        retry: false,
      })
      .catch(() => undefined);
    expect(client.getQueryData(keys.me)).toBeNull();
    expect(client.getQueryData(keys.members)).toBeUndefined();
  });

  it('reports answers that were no answer of the API, and nothing else', async () => {
    const s = fakeServer({ 'POST /v1/client-errors': json(204) });
    const client = createQueryClient(s.api);
    const mutation = (error: ApiError) =>
      client
        .getMutationCache()
        .build(client, { mutationFn: () => Promise.reject(error) })
        .execute(undefined)
        .catch(() => undefined);
    await mutation(networkError(503));
    await mutation(networkError());
    await mutation(new ApiError(500, 'internal', 't-1'));
    await mutation(new ApiError(409, 'version_conflict'));
    await waitFor(() => {
      expect(s.to('POST /v1/client-errors')).toHaveLength(1);
    });
    expect(s.to('POST /v1/client-errors')[0]?.body).toMatchObject({ kind: 'network', status: 503 });
  });
});
