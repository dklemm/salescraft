// The licence allow-list for the web app's dependencies (decision "Licence allow-list for the web
// app's dependencies, checked in the gate"). licences.test.ts checks every package of
// web/package-lock.json against it in the gate (`make test-web`).

/** Permissive licences (SPDX ids): allowed for any dependency, shipped to users or not. */
export const PERMISSIVE: ReadonlySet<string> = new Set([
  'MIT',
  'ISC',
  'Apache-2.0',
  'BSD-2-Clause',
  'BSD-3-Clause',
  '0BSD',
  'BlueOak-1.0.0',
  'CC0-1.0',
]);

export interface Exception {
  /** The SPDX expression the package declares; a change of licence needs a new look. */
  licence: string;
  /** Allowed only as a development dependency (tooling, never shipped in the app). */
  devOnly: boolean;
  reason: string;
}

/**
 * Packages under any other licence, each with its reason. A key ending in `*` covers every package
 * whose name starts with the rest (a tool's per-platform binaries).
 */
export const EXCEPTIONS: Readonly<Record<string, Exception>> = {
  '@fontsource-variable/inter': {
    licence: 'OFL-1.1',
    devOnly: false,
    reason:
      'The Inter typeface: a font, an asset rather than code. The OFL allows bundling it with software ' +
      'when its licence travels with it: web/public/licences/inter.txt, served as /licences/inter.txt.',
  },
  'axe-core': {
    licence: 'MPL-2.0',
    devOnly: true,
    reason:
      "jsx-a11y's accessibility rules: lint tooling, used unmodified and never shipped; the MPL's " +
      'file-level copyleft binds only changes to its own files.',
  },
  '@axe-core/playwright': {
    licence: 'MPL-2.0',
    devOnly: true,
    reason:
      'Accessibility checks in the browser end-to-end suite (docs/proposals/design-system.md §4, step ' +
      '11): test tooling, used unmodified and never shipped.',
  },
  lightningcss: {
    licence: 'MPL-2.0',
    devOnly: true,
    reason: "Vite's CSS transformer: build tooling, used unmodified; its output is our own CSS.",
  },
  'lightningcss-*': {
    licence: 'MPL-2.0',
    devOnly: true,
    reason: "lightningcss's per-platform binaries (see lightningcss).",
  },
  argparse: {
    licence: 'Python-2.0',
    devOnly: true,
    reason: "js-yaml's argument parser, under the permissive Python licence: build tooling, not shipped.",
  },
  'caniuse-lite': {
    licence: 'CC-BY-4.0',
    devOnly: true,
    reason: 'Browser support data read by the build tools: data, not shipped in the app.',
  },
};

/** The exception covering a package, by exact name or `prefix*`. */
export function exceptionFor(name: string): Exception | undefined {
  const exact = EXCEPTIONS[name];
  if (exact) return exact;
  for (const [key, exception] of Object.entries(EXCEPTIONS)) {
    if (key.endsWith('*') && name.startsWith(key.slice(0, -1))) return exception;
  }
  return undefined;
}

/**
 * Whether an SPDX license expression is satisfied by the allowed ids: `A OR B` needs either, `A AND
 * B` both (AND binds tighter), with parentheses. `WITH` exceptions and unknown syntax are refused.
 */
export function expressionAllowed(expression: string, allowed: (id: string) => boolean): boolean {
  const tokens = expression.match(/\(|\)|[^\s()]+/g) ?? [];
  let at = 0;
  const fail = (): never => {
    throw new Error(`unsupported licence expression: ${JSON.stringify(expression)}`);
  };
  const primary = (): boolean => {
    const token = tokens[at++];
    if (token === undefined || token === ')' || token === 'AND' || token === 'OR' || token === 'WITH') {
      return fail();
    }
    if (token !== '(') return allowed(token);
    const value = or();
    if (tokens[at++] !== ')') fail();
    return value;
  };
  const and = (): boolean => {
    let value = primary();
    while (tokens[at] === 'AND') {
      at++;
      value = primary() && value;
    }
    return value;
  };
  const or = (): boolean => {
    let value = and();
    while (tokens[at] === 'OR') {
      at++;
      value = and() || value;
    }
    return value;
  };
  const result = or();
  if (at !== tokens.length) fail();
  return result;
}

export interface LockedPackage {
  name: string;
  path: string;
  licence: string | undefined;
  dev: boolean;
}

interface LockFile {
  packages?: Record<string, { license?: unknown; dev?: boolean; link?: boolean }>;
}

/** The installed packages of a package-lock.json (v2 or v3), without the root project and links. */
export function lockedPackages(lockJson: string): LockedPackage[] {
  const lock = JSON.parse(lockJson) as LockFile;
  return Object.entries(lock.packages ?? {})
    .filter(([path, entry]) => path !== '' && entry.link !== true)
    .map(([path, entry]) => ({
      name: path.slice(path.lastIndexOf('node_modules/') + 'node_modules/'.length),
      path,
      licence: typeof entry.license === 'string' ? entry.license : undefined,
      dev: entry.dev === true,
    }));
}

/** Why a package is not allowed, or undefined when it is. */
export function licenceProblem(pkg: LockedPackage): string | undefined {
  if (pkg.licence === undefined) return `${pkg.path}: declares no licence`;
  if (expressionAllowed(pkg.licence, (id) => PERMISSIVE.has(id))) return undefined;
  const exception = exceptionFor(pkg.name);
  if (!exception) return `${pkg.path}: ${pkg.licence} is not on the allow-list`;
  if (exception.licence !== pkg.licence) {
    return `${pkg.path}: now ${pkg.licence}, its exception is for ${exception.licence}`;
  }
  if (exception.devOnly && !pkg.dev) {
    return `${pkg.path}: ${pkg.licence} is allowed for development only, and this package ships`;
  }
  return undefined;
}
