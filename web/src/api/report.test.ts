import fc from 'fast-check';

import { fakeServer, json, problem } from '../test/fakeApi';
import { ApiError, networkError } from './client';
import { errorReport, maxReportsPerLoad, report, unseenByServer } from './report';

describe('errorReport', () => {
  it('names the error, the page and the answer it followed', () => {
    expect(errorReport('render', new TypeError('x is undefined'), '/members')).toEqual({
      kind: 'render',
      name: 'TypeError',
      message: 'x is undefined',
      path: '/members',
    });
    expect(errorReport('network', new ApiError(502, 'network', 't-1'), '/')).toEqual({
      kind: 'network',
      name: 'ApiError',
      message: '502 network',
      path: '/',
      status: 502,
      traceId: 't-1',
    });
    expect(errorReport('unhandled', 'a string', '/')).toMatchObject({ name: 'string', message: 'a string' });
    expect(errorReport('unhandled', 42, '/')).toMatchObject({ name: 'number' });
  });

  it('stays within what the server takes', () => {
    fc.assert(
      fc.property(fc.string({ maxLength: 3000 }), fc.string({ maxLength: 1000 }), (message, path) => {
        const r = errorReport('render', new Error(message), path);
        expect(r.message.length).toBeLessThanOrEqual(1000);
        expect(r.path.length).toBeLessThanOrEqual(500);
        expect((r.name ?? '').length).toBeLessThanOrEqual(100);
      }),
    );
  });

  it('takes the page path by default, never its fragment', () => {
    window.history.replaceState(null, '', '/accept-invite?x=1#token=secret');
    expect(errorReport('render', new Error('x')).path).toBe('/accept-invite');
  });
});

describe('report', () => {
  it('sends the report, and drops one that fails', async () => {
    const s = fakeServer({ 'POST /v1/client-errors': problem(429, 'too_many_attempts') });
    report(s.api, 'render', new Error('boom'));
    const offline = fakeServer({ 'POST /v1/client-errors': () => Promise.reject(new TypeError('offline')) });
    report(offline.api, 'render', new Error('boom'));
    await vi.waitFor(() => {
      expect(s.to('POST /v1/client-errors')).toHaveLength(1);
      expect(offline.to('POST /v1/client-errors')).toHaveLength(1);
    });
  });
});

describe('report, again', () => {
  it('sends an error that repeats once', async () => {
    window.history.replaceState(null, '', '/');
    const s = fakeServer({ 'POST /v1/client-errors': () => json(204) });
    report(s.api, 'unhandled', new TypeError('x is undefined'));
    report(s.api, 'unhandled', new TypeError('x is undefined'));
    report(s.api, 'render', new TypeError('x is undefined'));
    await vi.waitFor(() => {
      expect(s.to('POST /v1/client-errors').map((r) => r.body)).toEqual([
        { kind: 'unhandled', name: 'TypeError', message: 'x is undefined', path: '/' },
        { kind: 'render', name: 'TypeError', message: 'x is undefined', path: '/' },
      ]);
    });
  });

  it('sends at most maxReportsPerLoad reports, however the errors differ', async () => {
    await fc.assert(
      fc.asyncProperty(fc.array(fc.string({ maxLength: 20 }), { maxLength: 60 }), async (messages) => {
        const s = fakeServer({ 'POST /v1/client-errors': () => json(204) });
        for (const m of messages) report(s.api, 'unhandled', new Error(m));
        const want = Math.min(new Set(messages).size, maxReportsPerLoad);
        await vi.waitFor(() => {
          expect(s.to('POST /v1/client-errors')).toHaveLength(want);
        });
      }),
      { numRuns: 30 },
    );
  });
});

describe('unseenByServer', () => {
  it.each([
    ['a proxy error page', networkError(502), true],
    ['no answer at all', networkError(), false],
    ['a problem the server logged', new ApiError(500, 'internal', 't'), false],
    ['an expected refusal', new ApiError(403, 'forbidden'), false],
    ['no API error', new Error('x'), false],
  ])('%s: %s', (_, error, want) => {
    expect(unseenByServer(error)).toBe(want);
  });
});
