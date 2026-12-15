import fc from 'fast-check';

import { ApiError, call, csrfToken, ifMatch, unwrap } from './client';
import { fakeServer, json, problem } from '../test/fakeApi';

describe('csrfToken', () => {
  it('reads the CSRF cookie, with or without the __Host- prefix', () => {
    expect(csrfToken('a=1; __Host-crm_csrf=abc%2Bdef; b=2')).toBe('abc+def');
    expect(csrfToken('crm_csrf=xyz')).toBe('xyz');
    expect(csrfToken('crm_session=secret; other')).toBeUndefined();
    expect(csrfToken('')).toBeUndefined();
  });

  it('finds the token among any other cookies', () => {
    const name = fc.stringMatching(/^[a-z_]{1,12}$/).filter((n) => n !== 'crm_csrf');
    const value = fc.stringMatching(/^[A-Za-z0-9_-]{0,20}$/);
    fc.assert(
      fc.property(fc.array(fc.tuple(name, value)), value, fc.nat(), (others, token, at) => {
        const cookies = others.map(([n, v]) => `${n}=${v}`);
        cookies.splice(at % (cookies.length + 1), 0, `crm_csrf=${token}`);
        expect(csrfToken(cookies.join('; '))).toBe(token);
      }),
    );
  });
});

describe('the API client', () => {
  afterEach(() => {
    document.cookie = 'crm_csrf=; expires=Thu, 01 Jan 1970 00:00:00 GMT';
  });

  it("sends the session's CSRF token with every write, never with reads", async () => {
    document.cookie = 'crm_csrf=the-token';
    const s = fakeServer({
      'GET /v1/auth/me': json(401, { code: 'unauthenticated' }),
      'POST /v1/auth/logout': json(204),
    });
    await s.api.GET('/v1/auth/me');
    await s.api.POST('/v1/auth/logout');
    expect(s.to('GET /v1/auth/me')[0]?.headers.get('X-CSRF-Token')).toBeNull();
    expect(s.to('POST /v1/auth/logout')[0]?.headers.get('X-CSRF-Token')).toBe('the-token');
  });

  it('turns a problem into an ApiError with its status, code and trace id', async () => {
    const s = fakeServer({
      'GET /v1/members': new Response(JSON.stringify({ code: 'forbidden', status: 403, traceId: 't-1' }), {
        status: 403,
        headers: { 'Content-Type': 'application/problem+json' },
      }),
    });
    const err = await call(s.api.GET('/v1/members')).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect(err).toMatchObject({ status: 403, code: 'forbidden', traceId: 't-1' });
  });

  it('turns an answer that is no problem, or no answer at all, into a network error', async () => {
    const s = fakeServer({ 'GET /v1/members': new Response('<html>bad gateway</html>', { status: 502 }) });
    await expect(call(s.api.GET('/v1/members'))).rejects.toMatchObject({ status: 502, code: 'network' });
    s.on('GET /v1/members', () => Promise.reject(new TypeError('offline')));
    await expect(call(s.api.GET('/v1/members'))).rejects.toMatchObject({ status: 0, code: 'network' });
  });

  it('returns the data of a success', async () => {
    const s = fakeServer({ 'GET /v1/members': json(200, { members: [] }) });
    await expect(call(s.api.GET('/v1/members'))).resolves.toEqual({ members: [] });
    expect(unwrap({ data: 1, response: new Response(null, { status: 200 }) })).toBe(1);
    expect(() =>
      unwrap({ error: problem(500, 'internal'), response: new Response(null, { status: 500 }) }),
    ).toThrow(ApiError);
  });
});

describe('ifMatch', () => {
  it('writes a version as the strong entity tag commands expect', () => {
    expect(ifMatch(7)).toEqual({ 'If-Match': '"7"' });
  });
});
