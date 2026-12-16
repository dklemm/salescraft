// R-5.1.22: only the consent page, with its own fragment, is returned to after sign-in, once, and only
// within a connection request's lifetime; nothing stored can send the person anywhere else.
import fc from 'fast-check';

import { hasReturn, rememberReturn, RETURN_LIFETIME_MS, takeReturn } from './returnTo';

const ID = '01900000-0000-7000-8000-0000000000aa';

beforeEach(() => {
  sessionStorage.clear();
});

describe('returnTo', () => {
  it('returns once to the consent page remembered', () => {
    rememberReturn('/connect', `#request=${ID}`, 1000);
    expect(hasReturn()).toBe(true);
    expect(takeReturn(2000)).toBe(`/connect#request=${ID}`);
    expect(hasReturn()).toBe(false);
    expect(takeReturn(2000)).toBeNull();
  });

  it('remembers no other page', () => {
    rememberReturn('/deals', '', 1000);
    rememberReturn('/connect', '#request=x&next=https://evil.example', 1000);
    expect(hasReturn()).toBe(false);
  });

  it('forgets a page remembered longer ago than a request lives', () => {
    rememberReturn('/connect', '#error=invalid_client', 0);
    expect(takeReturn(RETURN_LIFETIME_MS)).toBe('/connect#error=invalid_client');
    rememberReturn('/connect', '#error=invalid_client', 0);
    expect(takeReturn(RETURN_LIFETIME_MS + 1)).toBeNull();
    rememberReturn('/connect', '#error=invalid_client', 5000);
    expect(takeReturn(4000)).toBeNull();
  });

  it('returns to nothing that was planted in storage', () => {
    for (const planted of [
      '//evil.example',
      '{"to":"//evil.example/connect","at":0}',
      '{"to":"/connect#x","at":0}',
      '[]',
      'null',
    ]) {
      sessionStorage.setItem('crm.returnTo', planted);
      expect(takeReturn(0), planted).toBeNull();
    }
  });

  it('returns only to the consent page, whatever is stored', () => {
    // Biased to the consent page and fragments near the valid ones, so generated input reaches the
    // fragment check and not only the path filter.
    const path = fc.constantFrom(
      '/connect',
      '/connect/',
      '//connect',
      '/Connect',
      '',
      '/deals',
      'https://evil.example/connect',
    );
    const hash = fc.oneof(
      fc.string(),
      fc.constantFrom('', '#', '#request=', '#error='),
      fc.string().map((s) => '#request=' + s),
      fc.string().map((s) => '#error=' + s),
      fc.uuid().map((u) => '#request=' + u),
      fc.uuid().map((u) => '#request=' + u.toUpperCase()),
      fc.tuple(fc.uuid(), fc.string({ minLength: 1 })).map(([u, s]) => '#request=' + u + s),
      fc.stringMatching(/^[a-z_]{1,64}$/).map((c) => '#error=' + c),
      fc.stringMatching(/^[a-z_]{65,70}$/).map((c) => '#error=' + c),
    );
    const valid = /^(#(request=[0-9a-fA-F-]{36}|error=[a-z_]{1,64})?)?$/;
    fc.assert(
      fc.property(path, hash, (p, h) => {
        sessionStorage.setItem('crm.returnTo', JSON.stringify({ to: p + h, at: 0 }));
        const want = p === '/connect' && valid.test(h) ? p + h : null;
        expect(takeReturn(0)).toBe(want);
      }),
    );
    // Anything at all stored is the consent page with its own fragment, or nothing.
    fc.assert(
      fc.property(fc.string(), fc.string(), (p, h) => {
        sessionStorage.setItem('crm.returnTo', JSON.stringify({ to: p + h, at: 0 }));
        const to = takeReturn(0);
        if (to !== null) expect(to).toMatch(/^\/connect(#(request=[0-9a-fA-F-]{36}|error=[a-z_]{1,64})?)?$/);
      }),
    );
  });

  it('survives storage that refuses', () => {
    const broken = {
      getItem: () => {
        throw new Error('denied');
      },
      setItem: () => {
        throw new Error('denied');
      },
      removeItem: () => {
        throw new Error('denied');
      },
    } as unknown as Storage;
    expect(() => {
      rememberReturn('/connect', '', 0, broken);
    }).not.toThrow();
    expect(takeReturn(0, broken)).toBeNull();
    expect(hasReturn(broken)).toBe(false);
  });
});
