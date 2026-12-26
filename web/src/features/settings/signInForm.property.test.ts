// docs/SPEC.md R-4.5.19, R-5.1.28: the allowed domains typed in one field, and what the provider form
// sends. The server normalises the domains; the field only splits them.
import fc from 'fast-check';

import type { Schemas } from '../../api/client';
import { changed, domainsFrom, domainsText, formOf, providerInput, secretState } from './signInForm';

/** A domain-like word: no separator in it. */
const domain = fc.stringMatching(/^[a-z0-9][a-z0-9.-]{0,20}$/u);
const separator = fc.constantFrom(',', ', ', ' ', ';', '\n', ' , ', '\t');

const PROVIDER: Schemas['SignInProvider'] = {
  displayName: 'Acme SSO',
  issuer: 'https://idp.example.com',
  clientId: 'crm',
  hasClientSecret: true,
  secretReadable: true,
  allowedDomains: ['example.com'],
  newcomerAccess: { allLines: false, businessLines: [] },
  version: 1,
  createdAt: '2026-12-22T10:00:00Z',
};

describe('the allowed domains', () => {
  it('come back as typed from the text the field shows', () => {
    fc.assert(
      fc.property(fc.uniqueArray(domain, { maxLength: 50 }), (domains) => {
        expect(domainsFrom(domainsText(domains))).toEqual(domains);
      }),
    );
  });

  it('are split at any separator, each once, never blank', () => {
    fc.assert(
      fc.property(fc.array(fc.tuple(domain, separator), { maxLength: 20 }), separator, (parts, lead) => {
        const text = lead + parts.map(([d, sep]) => d + sep).join('');
        const out = domainsFrom(text);
        expect(out).toEqual([...new Set(parts.map(([d]) => d))]);
        for (const d of out) expect(d).toMatch(/^[^\s,;]+$/u);
      }),
    );
  });

  it('are none for an empty or blank field', () => {
    for (const text of ['', ' ', ', ;', '\n\t']) expect(domainsFrom(text)).toEqual([]);
  });
});

describe('the provider form', () => {
  it('changes nothing as the provider was read, and anything once edited', () => {
    fc.assert(
      fc.property(
        fc.record({ displayName: fc.string(), clientId: fc.string(), clientSecret: fc.string() }),
        (edit) => {
          const form = { ...formOf(PROVIDER), ...edit };
          const same =
            edit.displayName === PROVIDER.displayName &&
            edit.clientId === PROVIDER.clientId &&
            edit.clientSecret === '';
          expect(changed(form, PROVIDER)).toBe(!same);
        },
      ),
    );
    expect(changed(formOf(PROVIDER), PROVIDER)).toBe(false);
    expect(changed(formOf(undefined), undefined)).toBe(true);
  });

  it('sends the secret only when one was typed', () => {
    fc.assert(
      fc.property(fc.string(), (secret) => {
        const input = providerInput({ ...formOf(PROVIDER), clientSecret: secret });
        expect('clientSecret' in input).toBe(secret !== '');
      }),
    );
  });

  it('sends newcomers either all lines or the chosen ones, never both', () => {
    expect(
      providerInput({ ...formOf(PROVIDER), newcomers: { allLines: true, businessLines: ['x'] } })
        .newcomerAccess,
    ).toEqual({
      allLines: true,
    });
    expect(providerInput(formOf(PROVIDER)).newcomerAccess).toEqual({ allLines: false, businessLines: [] });
  });

  it('tells the secret’s three states apart', () => {
    expect(secretState(undefined)).toBe('none');
    expect(secretState({ ...PROVIDER, hasClientSecret: false, secretReadable: false })).toBe('none');
    expect(secretState(PROVIDER)).toBe('stored');
    expect(secretState({ ...PROVIDER, secretReadable: false })).toBe('enterAgain');
  });
});
