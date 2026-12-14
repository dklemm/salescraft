// The app under the Content Security Policy (docs/SPEC.md R-4.2.3). crmd answers every load of the
// page with a fresh nonce in <meta name="csp-nonce"> and in its CSP's style-src; the <style> elements
// the app's libraries inject (Radix's scroll lock, through react-style-singleton) carry it, read from
// get-nonce. Violations of the policy are reported, since a blocked style or script means part of the
// app silently does not work.
import { setNonce } from 'get-nonce';

import type { Api } from '../api/client';
import { reportViolation } from '../api/report';

/** A CSP nonce source's value (CSP Level 3, base64-value); crmd writes 22 base64url characters. */
const nonceShape = /^[A-Za-z0-9+/_-]+={0,2}$/;

/**
 * The nonce crmd wrote into the page, or undefined where there is none: no meta, or the placeholder
 * of a page crmd did not serve (Vite's development server, which sends no CSP).
 */
export function readNonce(doc: Document = document): string | undefined {
  const content = doc.querySelector('meta[name="csp-nonce"]')?.getAttribute('content') ?? '';
  return nonceShape.test(content) ? content : undefined;
}

/** Gives the page's nonce to the <style> elements the app injects; call once, before the first render. */
export function applyNonce(doc: Document = document): string | undefined {
  const nonce = readNonce(doc);
  if (nonce !== undefined) setNonce(nonce);
  return nonce;
}

/** Reports every CSP violation in the page (once per directive and what it blocked); returns the unsubscribe. */
export function listenForViolations(api: Api, doc: Document = document): () => void {
  const onViolation = (e: SecurityPolicyViolationEvent) => {
    reportViolation(api, e);
  };
  doc.addEventListener('securitypolicyviolation', onViolation);
  return () => {
    doc.removeEventListener('securitypolicyviolation', onViolation);
  };
}
