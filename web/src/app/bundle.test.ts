// The production build (the gate's build-web) stays split: no chunk passes Vite's 500 kB warning, the
// build warns of nothing, each feature's pages load from chunks of their own on first use (app/lazy.tsx),
// and the libraries only some pages use (drag and drop, Markdown) are not loaded with the entry
// (task design-system/13; CLAUDE.md "Every failure is ours": a warning of the gate is fixed, not raised).
// It runs in jsdom like every test here (src/test/setup.ts needs it); Vite builds there all the same.
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

import { build, createLogger, type Plugin, type Rolldown } from 'vite';

/** Vite's chunkSizeWarningLimit, which stays at its default: 500 kB. */
const LIMIT_BYTES = 500 * 1000;

type Chunk = Rolldown.OutputChunk;

/** A list of routes (app/routes.tsx, features/<feature>/routes.tsx) and what it imports. */
interface RoutesModule {
  id: string;
  imports: string[];
  dynamicImports: string[];
}

const routesModule = /\/src\/(app|features\/[^/]+)\/routes\.tsx$/;

/** Records the imports of every routes.tsx as the build resolved them. */
function routesModules(found: RoutesModule[]): Plugin {
  return {
    name: 'crm-routes-modules',
    buildEnd() {
      for (const id of this.getModuleIds()) {
        if (!routesModule.test(normalise(id))) continue;
        const info = this.getModuleInfo(id);
        if (info === null) continue;
        found.push({
          id: normalise(id),
          imports: info.importedIds.map(normalise),
          dynamicImports: info.dynamicallyImportedIds.map(normalise),
        });
      }
    },
  };
}

async function buildApp(): Promise<{ chunks: Chunk[]; warnings: string[]; routes: RoutesModule[] }> {
  const routes: RoutesModule[] = [];
  const warnings: string[] = [];
  const logger = createLogger('warn');
  const collect = (message: string) => {
    warnings.push(message);
  };
  logger.warn = collect;
  logger.warnOnce = collect;
  // Vitest runs with NODE_ENV=test, which would make Vite build React's development code.
  const nodeEnv = process.env['NODE_ENV'];
  process.env['NODE_ENV'] = 'production';
  // Written, to a directory of its own: Vite reports chunk sizes only when it writes the build.
  const outDir = mkdtempSync(join(tmpdir(), 'crm-web-bundle-'));
  try {
    const result = await build({
      mode: 'production',
      customLogger: logger,
      logLevel: 'warn',
      build: { outDir, emptyOutDir: true },
      plugins: [routesModules(routes)],
    });
    const outputs = Array.isArray(result) ? result : [result];
    const chunks = outputs.flatMap((o) =>
      'output' in o ? o.output.filter((c): c is Chunk => c.type === 'chunk') : [],
    );
    return { chunks, warnings, routes };
  } finally {
    process.env['NODE_ENV'] = nodeEnv;
    rmSync(outDir, { recursive: true, force: true });
  }
}

/** The chunks the entry loads before anything renders: the entry and what it imports, statically. */
function loadedWithEntry(chunks: readonly Chunk[]): Chunk[] {
  const byName = new Map(chunks.map((c) => [c.fileName, c]));
  const entry = chunks.find((c) => c.isEntry && c.name === 'index');
  if (entry === undefined) throw new Error('the build has no index entry');
  const seen = new Map<string, Chunk>();
  const queue = [entry];
  for (let chunk = queue.pop(); chunk !== undefined; chunk = queue.pop()) {
    if (seen.has(chunk.fileName)) continue;
    seen.set(chunk.fileName, chunk);
    for (const name of chunk.imports) {
      const next = byName.get(name);
      if (next !== undefined) queue.push(next);
    }
  }
  return [...seen.values()];
}

const normalise = (id: string) => id.replaceAll('\\', '/');

describe('the production build', () => {
  let chunks: Chunk[] = [];
  let warnings: string[] = [];
  let routes: RoutesModule[] = [];
  beforeAll(async () => {
    ({ chunks, warnings, routes } = await buildApp());
  }, 120_000);

  it('has no chunk over 500 kB, and warns of nothing', () => {
    expect(chunks.length).toBeGreaterThan(1);
    const over = chunks
      .map((c) => ({ file: c.fileName, bytes: Buffer.byteLength(c.code) }))
      .filter((c) => c.bytes > LIMIT_BYTES);
    expect(over).toEqual([]);
    expect(warnings).toEqual([]);
  });

  it('loads each feature’s pages on first use, not with the entry', () => {
    const eager = new Set(loadedWithEntry(chunks).flatMap((c) => c.moduleIds.map(normalise)));
    // Derived from the routes, so a later feature's are checked too: every routes.tsx imports the
    // features' modules (its pages) only dynamically, and none of them loads with the entry.
    expect(routes.map((r) => r.id.replace(/^.*\/src\//, ''))).toEqual(
      expect.arrayContaining(['app/routes.tsx', 'features/deals/routes.tsx', 'features/settings/routes.tsx']),
    );
    for (const r of routes) {
      expect(
        r.imports.filter((m) => m.includes('/src/features/') && !routesModule.test(m)),
        `${r.id} imports pages without lazyPage`,
      ).toEqual([]);
      expect(r.dynamicImports.length, `${r.id} has pages`).toBeGreaterThan(0);
      expect(
        r.dynamicImports.filter((m) => eager.has(m)),
        `${r.id}'s pages load with the entry`,
      ).toEqual([]);
    }
    // The pages are in the build all the same.
    for (const page of ['today/Today.tsx', 'deals/DealsPage.tsx', 'settings/Pipelines.tsx']) {
      expect(
        chunks.some((c) => c.moduleIds.some((m) => normalise(m).endsWith(`/src/features/${page}`))),
        `${page} is in the build`,
      ).toBe(true);
    }
    // The shell and sign-in stay in the entry: the first screen needs no second round trip for them.
    for (const kept of ['src/features/shell/Shell.tsx', 'src/features/auth/Login.tsx', 'src/i18n/index.ts']) {
      expect(
        [...eager].some((m) => m.endsWith(kept)),
        `${kept} loads with the entry`,
      ).toBe(true);
    }
  });

  it('leaves the libraries only some pages use out of what the entry loads', () => {
    const eager = loadedWithEntry(chunks).flatMap((c) => c.moduleIds.map(normalise));
    for (const library of ['/node_modules/@dnd-kit/', '/node_modules/react-markdown/']) {
      expect(eager.filter((m) => m.includes(library))).toEqual([]);
      expect(chunks.some((c) => c.moduleIds.some((m) => normalise(m).includes(library)))).toBe(true);
    }
  });
});
