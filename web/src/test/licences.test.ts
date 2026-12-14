// The licence allow-list in the gate (decision "Licence allow-list for the web app's dependencies,
// checked in the gate"): every package of the lockfile is permissive or a named exception.
import interLicence from '@fontsource-variable/inter/LICENSE?raw';
import fc from 'fast-check';

import lockJson from '../../package-lock.json?raw';
import shippedInterLicence from '../../public/licences/inter.txt?raw';
import {
  EXCEPTIONS,
  PERMISSIVE,
  exceptionFor,
  expressionAllowed,
  licenceProblem,
  lockedPackages,
  type LockedPackage,
} from './licences';

describe('the lockfile', () => {
  const packages = lockedPackages(lockJson);

  it('holds packages to check', () => {
    expect(packages.length).toBeGreaterThan(100);
  });

  it('has only allowed licences', () => {
    expect(packages.map(licenceProblem).filter((p) => p !== undefined)).toEqual([]);
  });

  it('ships Inter with its licence, current with the package', () => {
    expect(shippedInterLicence).toBe(interLicence);
    expect(shippedInterLicence).toContain('SIL OPEN FONT LICENSE Version 1.1');
  });
});

describe('licenceProblem', () => {
  const pkg = (over: Partial<LockedPackage>): LockedPackage => ({
    name: 'x',
    path: 'node_modules/x',
    licence: 'MIT',
    dev: false,
    ...over,
  });

  it('allows permissive licences and expressions with a permissive choice', () => {
    expect(licenceProblem(pkg({ licence: 'Apache-2.0' }))).toBeUndefined();
    expect(licenceProblem(pkg({ licence: '(MIT OR CC-BY-4.0)' }))).toBeUndefined();
  });

  it('refuses a package without a licence', () => {
    expect(licenceProblem(pkg({ licence: undefined }))).toMatch(/declares no licence/);
  });

  it('refuses a licence that is neither permissive nor an exception', () => {
    expect(licenceProblem(pkg({ licence: 'GPL-3.0-only' }))).toMatch(/not on the allow-list/);
    expect(licenceProblem(pkg({ licence: 'MIT AND GPL-3.0-only' }))).toMatch(/not on the allow-list/);
  });

  it('refuses an excepted package whose licence changed', () => {
    expect(licenceProblem(pkg({ name: 'axe-core', licence: 'GPL-3.0-only', dev: true }))).toMatch(
      /its exception is for MPL-2.0/,
    );
  });

  it('allows a development-only exception in development only', () => {
    expect(licenceProblem(pkg({ name: 'axe-core', licence: 'MPL-2.0', dev: true }))).toBeUndefined();
    expect(licenceProblem(pkg({ name: 'axe-core', licence: 'MPL-2.0', dev: false }))).toMatch(/ships/);
  });

  it('allows the font in the app', () => {
    expect(licenceProblem(pkg({ name: '@fontsource-variable/inter', licence: 'OFL-1.1' }))).toBeUndefined();
  });

  it('matches prefix exceptions', () => {
    expect(exceptionFor('lightningcss-linux-x64-gnu')).toBe(EXCEPTIONS['lightningcss-*']);
    expect(exceptionFor('lightningcss')).toBe(EXCEPTIONS['lightningcss']);
    expect(exceptionFor('left-pad')).toBeUndefined();
  });

  it('gives every exception a reason and keeps it off the permissive list', () => {
    for (const [name, exception] of Object.entries(EXCEPTIONS)) {
      expect(exception.reason.length, name).toBeGreaterThan(20);
      expect(PERMISSIVE.has(exception.licence), name).toBe(false);
    }
  });
});

describe('lockedPackages', () => {
  it('names nested packages by their own name and leaves out the root and links', () => {
    const lock = JSON.stringify({
      packages: {
        '': { license: 'UNLICENSED' },
        'node_modules/a': { license: 'MIT' },
        'node_modules/a/node_modules/@s/b': { license: 'ISC', dev: true },
        'node_modules/c': { license: { type: 'MIT' } },
        'node_modules/linked': { link: true },
      },
    });
    expect(lockedPackages(lock)).toEqual([
      { name: 'a', path: 'node_modules/a', licence: 'MIT', dev: false },
      { name: '@s/b', path: 'node_modules/a/node_modules/@s/b', licence: 'ISC', dev: true },
      { name: 'c', path: 'node_modules/c', licence: undefined, dev: false },
    ]);
  });
});

describe('expressionAllowed', () => {
  const id = fc.constantFrom('MIT', 'ISC', 'Apache-2.0', 'GPL-3.0-only', 'MPL-2.0', 'CC-BY-4.0');
  const ok = (license: string) => PERMISSIVE.has(license);

  it('allows a single id exactly when the id is allowed', () => {
    fc.assert(fc.property(id, (license) => expressionAllowed(license, ok) === ok(license)));
  });

  it('allows OR when any alternative is allowed, AND when all are', () => {
    fc.assert(
      fc.property(fc.array(id, { minLength: 1, maxLength: 5 }), (ids) => {
        const anyOk = ids.some(ok);
        const allOk = ids.every(ok);
        return (
          expressionAllowed(ids.join(' OR '), ok) === anyOk &&
          expressionAllowed(`(${ids.join(' OR ')})`, ok) === anyOk &&
          expressionAllowed(ids.join(' AND '), ok) === allOk
        );
      }),
    );
  });

  it('binds AND tighter than OR, and follows parentheses', () => {
    fc.assert(
      fc.property(id, id, id, (a, b, c) => {
        const tight = ok(a) || (ok(b) && ok(c));
        const grouped = (ok(a) || ok(b)) && ok(c);
        return (
          expressionAllowed(`${a} OR ${b} AND ${c}`, ok) === tight &&
          expressionAllowed(`(${a} OR ${b}) AND ${c}`, ok) === grouped
        );
      }),
    );
  });

  it('refuses expressions it cannot read', () => {
    for (const bad of [
      '',
      'MIT OR',
      '(MIT',
      'MIT)',
      'OR MIT',
      'MIT MIT',
      'GPL-2.0 WITH Classpath-exception-2.0',
    ]) {
      expect(() => expressionAllowed(bad, ok), bad).toThrow(/unsupported licence expression/);
    }
  });
});
