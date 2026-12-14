import fc from 'fast-check';

import { fakeServer, json, problem } from '../test/fakeApi';
import { ApiError, networkError } from './client';
import {
  errorReport,
  foreignViolation,
  maxReportsPerLoad,
  report,
  reportViolation,
  unseenByServer,
  violationReport,
} from './report';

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

// docs/SPEC.md §5.3: a CSP violation is reported with its directive and what it blocked, never a
// URL's path or query (they may carry personal data).
describe('violationReport', () => {
  it.each([
    ['inline', 'inline'],
    ['eval', 'eval'],
    ['wasm-eval', 'wasm-eval'],
    ['https://cdn.example:8443/font.woff2?user=olive', 'https://cdn.example:8443'],
    ['wss://live.example/socket', 'wss://live.example'],
    ['data:image/png;base64,AAAA', 'data:'],
    ['blob:https://app.example/8a9e', 'https://app.example'],
    ['', 'unknown'],
    ['not a url at all', 'unknown'],
  ])('reports %j as %j', (blockedURI, message) => {
    expect(violationReport({ effectiveDirective: 'style-src-elem', blockedURI }, '/members')).toEqual({
      kind: 'csp',
      name: 'style-src-elem',
      message,
      path: '/members',
    });
  });

  it('names an unknown directive', () => {
    expect(violationReport({ effectiveDirective: '', blockedURI: 'inline' }, '/').name).toBe('unknown');
  });

  it('never reports more of a URL than its origin, and stays within what the server takes', () => {
    fc.assert(
      fc.property(
        fc.webUrl({ withQueryParameters: true, withFragments: true }),
        fc.string({ maxLength: 300 }),
        (url, directive) => {
          const r = violationReport({ effectiveDirective: directive, blockedURI: url }, '/');
          expect(r.message).toBe(new URL(url).origin);
          expect((r.name ?? '').length).toBeLessThanOrEqual(100);
        },
      ),
    );
    fc.assert(
      fc.property(fc.string({ maxLength: 3000 }), (blockedURI) => {
        const { message } = violationReport({ effectiveDirective: 'img-src', blockedURI }, '/');
        expect(message.length).toBeLessThanOrEqual(1000);
        // A keyword of the browser's, a URL's origin or scheme, or unknown: never the URL itself.
        const keyword = /^[a-z][a-z-]*$/.test(message);
        const scheme = /^[a-z][a-z0-9+.-]*:$/.test(message);
        const origin = !keyword && !scheme && new URL(message).origin === message;
        expect(keyword || scheme || origin).toBe(true);
      }),
    );
  });
});

describe('reportViolation', () => {
  it('sends a violation once per directive and what it blocked', async () => {
    window.history.replaceState(null, '', '/');
    const s = fakeServer({ 'POST /v1/client-errors': () => json(204) });
    reportViolation(s.api, { effectiveDirective: 'style-src-elem', blockedURI: 'inline' });
    reportViolation(s.api, { effectiveDirective: 'style-src-elem', blockedURI: 'inline' });
    reportViolation(s.api, { effectiveDirective: 'style-src-elem', blockedURI: 'https://x.example/a.css' });
    reportViolation(s.api, { effectiveDirective: 'style-src-elem', blockedURI: 'https://x.example/b.css' });
    await vi.waitFor(() => {
      expect(s.to('POST /v1/client-errors').map((r) => r.body)).toEqual([
        { kind: 'csp', name: 'style-src-elem', message: 'inline', path: '/' },
        { kind: 'csp', name: 'style-src-elem', message: 'https://x.example', path: '/' },
      ]);
    });
  });
});

// docs/SPEC.md §5.3: the app reports its own failures; a violation caused by a browser extension
// (injecting a <style> into the page, or one of its own files blocked) is not one
// (assumed 2026-12-14, review question web#1 / server-core#2).
describe('foreignViolation', () => {
  const extensionSchemes = [
    'chrome-extension',
    'moz-extension',
    'safari-web-extension',
    'safari-extension',
    'ms-browser-extension',
  ];
  const extensionURL = fc
    .tuple(fc.constantFrom(...extensionSchemes), fc.stringMatching(/^[a-z0-9]{1,32}$/), fc.webPath())
    .map(([scheme, id, path]) => `${scheme}://${id}${path}`);

  it('is any violation whose code ran from, or that blocked, a browser extension', () => {
    fc.assert(
      fc.property(extensionURL, fc.webUrl(), fc.boolean(), (ext, web, fromSource) => {
        const v = fromSource
          ? { effectiveDirective: 'style-src-elem', blockedURI: 'inline', sourceFile: ext }
          : { effectiveDirective: 'img-src', blockedURI: ext, sourceFile: web };
        expect(foreignViolation(v)).toBe(true);
      }),
    );
  });

  it('is no violation of code the page loaded over http or https', () => {
    fc.assert(
      fc.property(
        fc.webUrl(),
        fc.constantFrom('inline', 'eval', 'data', 'https://x.example/a.css'),
        (source, blockedURI) => {
          expect(
            foreignViolation({ effectiveDirective: 'style-src-elem', blockedURI, sourceFile: source }),
          ).toBe(false);
        },
      ),
    );
  });

  it.each([
    ['no sourceFile', {}],
    ['an empty sourceFile', { sourceFile: '' }],
    ['a sourceFile that is no URL', { sourceFile: 'not a url' }],
  ])('is not foreign with %s', (_, source) => {
    expect(foreignViolation({ effectiveDirective: 'style-src-elem', blockedURI: 'inline', ...source })).toBe(
      false,
    );
  });

  it('is not reported', async () => {
    window.history.replaceState(null, '', '/');
    const s = fakeServer({ 'POST /v1/client-errors': () => json(204) });
    reportViolation(s.api, {
      effectiveDirective: 'style-src-elem',
      blockedURI: 'inline',
      sourceFile: 'chrome-extension://abcdefghijklmnop/content.js',
    });
    reportViolation(s.api, { effectiveDirective: 'img-src', blockedURI: 'moz-extension://1234/icon.png' });
    reportViolation(s.api, {
      effectiveDirective: 'style-src-elem',
      blockedURI: 'inline',
      sourceFile: 'https://acme.crm.example/assets/index-abc.js',
    });
    await vi.waitFor(() => {
      expect(s.to('POST /v1/client-errors').map((r) => r.body)).toEqual([
        { kind: 'csp', name: 'style-src-elem', message: 'inline', path: '/' },
      ]);
    });
  });
});
