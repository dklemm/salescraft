import * as DropdownMenu from '@radix-ui/react-dropdown-menu';
import { render, screen } from '@testing-library/react';
import fc from 'fast-check';
import { getNonce } from 'get-nonce';
import { createElement } from 'react';

import { fakeServer, json } from '../test/fakeApi';
import { applyNonce, listenForViolations, readNonce } from './csp';

/** A page whose head carries the csp-nonce meta with content. */
function page(content?: string): Document {
  const doc = document.implementation.createHTMLDocument('');
  if (content !== undefined) {
    const meta = doc.createElement('meta');
    meta.name = 'csp-nonce';
    meta.content = content;
    doc.head.append(meta);
  }
  return doc;
}

/** What crmd writes: 16 random bytes, base64url without padding (server/internal/webui NewNonce). */
const crmdNonce = fc.uint8Array({ minLength: 16, maxLength: 16 }).map((b) =>
  btoa(String.fromCharCode(...b))
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/, ''),
);

/** A violation event as the browser fires it (jsdom has no SecurityPolicyViolationEvent). */
function violation(effectiveDirective: string, blockedURI: string, sourceFile = ''): Event {
  return Object.assign(new Event('securitypolicyviolation', { bubbles: true }), {
    effectiveDirective,
    blockedURI,
    sourceFile,
  });
}

// R-4.2.3: the app's <style> elements carry the nonce crmd wrote into the page.
describe('readNonce', () => {
  it('reads any nonce crmd writes', () => {
    fc.assert(
      fc.property(crmdNonce, (nonce) => {
        expect(nonce).toHaveLength(22);
        expect(readNonce(page(nonce))).toBe(nonce);
      }),
    );
  });

  it.each([
    ['no meta', undefined],
    ['an empty meta', ''],
    ['the placeholder of a page crmd did not serve (Vite in development)', '{{CSP_NONCE}}'],
    ['something that is no nonce', "a' 'unsafe-inline"],
  ])('has none for %s', (_, content) => {
    expect(readNonce(page(content))).toBeUndefined();
  });
});

describe('applyNonce', () => {
  it('hands the nonce to get-nonce, which react-style-singleton reads', () => {
    expect(applyNonce(page('AbCdEfGhIjKlMnOpQrSt-_'))).toBe('AbCdEfGhIjKlMnOpQrSt-_');
    expect(getNonce()).toBe('AbCdEfGhIjKlMnOpQrSt-_');
  });

  it('sets nothing without a nonce', () => {
    applyNonce(page('first_nonce_0123456789'));
    expect(applyNonce(page('{{CSP_NONCE}}'))).toBeUndefined();
    expect(getNonce()).toBe('first_nonce_0123456789');
  });

  // The nonce reaches the <style> Radix injects for its scroll lock only while react-style-singleton
  // reads the same get-nonce module we pin (decision 2026-12-14 "A per-response CSP nonce for style
  // elements"): a nested copy of get-nonce under react-style-singleton would fail this.
  it("reaches the style Radix's dropdown menu injects", async () => {
    applyNonce(page('radix_nonce_0123456789'));
    const before = new Set(document.head.querySelectorAll('style'));
    const { unmount } = render(
      createElement(
        DropdownMenu.Root,
        { open: true },
        createElement(DropdownMenu.Trigger, null, 'Open'),
        createElement(
          DropdownMenu.Portal,
          null,
          createElement(DropdownMenu.Content, null, createElement(DropdownMenu.Item, null, 'Item')),
        ),
      ),
    );
    try {
      await screen.findByRole('menuitem');
      const styles = [...document.head.querySelectorAll('style')].filter((el) => !before.has(el));
      expect(styles).not.toHaveLength(0);
      for (const el of styles) expect(el.getAttribute('nonce')).toBe('radix_nonce_0123456789');
    } finally {
      unmount();
    }
  });

  it('reads the document by default', () => {
    document.head.append(
      Object.assign(document.createElement('meta'), { name: 'csp-nonce', content: 'from_the_page_0123456' }),
    );
    try {
      expect(applyNonce()).toBe('from_the_page_0123456');
    } finally {
      document.head.querySelector('meta[name="csp-nonce"]')?.remove();
    }
  });
});

// docs/SPEC.md §5.3: what the CSP blocked is reported, once per directive and blocked origin.
describe('listenForViolations', () => {
  it('reports violations until stopped', async () => {
    window.history.replaceState(null, '', '/members?q=1');
    const s = fakeServer({ 'POST /v1/client-errors': () => json(204) });
    const stop = listenForViolations(s.api);
    document.body.dispatchEvent(violation('style-src-elem', 'inline'));
    document.dispatchEvent(violation('style-src-elem', 'inline'));
    document.dispatchEvent(violation('img-src', 'https://tracker.example/pixel.gif?user=olive@example.com'));
    stop();
    document.dispatchEvent(violation('script-src-elem', 'eval'));
    await vi.waitFor(() => {
      expect(s.to('POST /v1/client-errors').map((r) => r.body)).toEqual([
        { kind: 'csp', name: 'style-src-elem', message: 'inline', path: '/members' },
        { kind: 'csp', name: 'img-src', message: 'https://tracker.example', path: '/members' },
      ]);
    });
  });

  // A browser extension's injected style is not the app's failure (assumed 2026-12-14, review
  // question web#1; report.ts foreignViolation).
  it('does not report violations of browser extensions', async () => {
    window.history.replaceState(null, '', '/');
    const s = fakeServer({ 'POST /v1/client-errors': () => json(204) });
    const stop = listenForViolations(s.api);
    document.dispatchEvent(
      violation('style-src-attr', 'inline', 'chrome-extension://abcdefghijklmnop/content.js'),
    );
    document.dispatchEvent(violation('style-src-elem', 'inline', 'moz-extension://1234/inject.js'));
    document.dispatchEvent(violation('script-src-elem', 'eval', 'https://acme.crm.example/assets/index.js'));
    stop();
    await vi.waitFor(() => {
      expect(s.to('POST /v1/client-errors').map((r) => r.body)).toEqual([
        { kind: 'csp', name: 'script-src-elem', message: 'eval', path: '/' },
      ]);
    });
  });
});
