import react from '@vitejs/plugin-react';
import type { Plugin } from 'vite';
import { configDefaults, defineConfig } from 'vitest/config';

// The theme's boot script (src/ui/theme/boot.ts) as /theme.js: a classic script, first in <head>, so a
// stored theme applies before first paint and before the stylesheet loads. Written in TypeScript and
// built here, rather than kept as a file in public/, so it is type-checked and linted like the rest
// (docs/decisions: "The theme's boot script is built from TypeScript into /theme.js").
const THEME_BOOT = 'src/ui/theme/boot.ts';
const THEME_JS = 'theme.js';

function themeBoot(): Plugin {
  let building = false;
  return {
    name: 'crm-theme-boot',
    configResolved(config) {
      building = config.command === 'build';
    },
    // Development: answer /theme.js with the transformed source.
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        if (req.url !== `/${THEME_JS}`) {
          next();
          return;
        }
        server.transformRequest(`/${THEME_BOOT}`).then(
          (result) => {
            res.setHeader('Content-Type', 'text/javascript');
            res.end(result?.code ?? '');
          },
          (error: unknown) => {
            next(error);
          },
        );
      });
    },
    // Build: an entry of its own with a fixed, unhashed name (crmd serves it no-cache, R-4.2.2).
    buildStart() {
      if (!building) return;
      this.emitFile({ type: 'chunk', id: THEME_BOOT, fileName: THEME_JS });
    },
    // A classic script may not import or export: refuse a boot script that does.
    generateBundle(_options, bundle) {
      if (!building) return;
      const chunk = bundle[THEME_JS];
      if (chunk?.type !== 'chunk') {
        this.error(`${THEME_JS} is missing from the build`);
      }
      if (chunk.imports.length > 0 || chunk.dynamicImports.length > 0 || chunk.exports.length > 0) {
        this.error(`${THEME_BOOT} must be self-contained: no import or export`);
      }
    },
    // Injected after Vite's own processing, which would otherwise try to bundle a classic script.
    transformIndexHtml: {
      order: 'post',
      handler: () => [{ tag: 'script', attrs: { src: `/${THEME_JS}` }, injectTo: 'head-prepend' }],
    },
  };
}

// The SPA is served by crmd (server/internal/webui), which embeds dist/ (`make build-web`). In
// development, `npm run dev` proxies the API to a crmd on localhost:8080.
export default defineConfig({
  plugins: [react(), themeBoot()],
  build: {
    outDir: 'dist',
    assetsDir: 'assets',
    // Hashed file names under assets/ are what crmd caches for a year (immutable).
    sourcemap: false,
    rolldownOptions: {
      output: {
        // Libraries change less often than the app: their own chunks stay cached across releases. No
        // chunk may pass Vite's 500 kB warning (src/app/bundle.test.ts): pages load lazily from chunks
        // of their own (src/app/lazy.tsx), and the libraries only some pages use get groups of their own,
        // ahead of the groups the entry loads, so they load with those pages and not before.
        codeSplitting: {
          groups: [
            // The translations, one chunk per locale: together they would pass 500 kB.
            {
              debugName: 'messages',
              name: (id) => {
                const locale = /[\\/]src[\\/]i18n[\\/]locales[\\/]([^\\/]+)[\\/]/.exec(id)?.[1];
                return locale === undefined ? null : `messages-${locale}`;
              },
              test: /[\\/]src[\\/]i18n[\\/]locales[\\/]/,
            },
            { name: 'react', test: /node_modules[\\/](react|react-dom|scheduler)[\\/]/ },
            // Drag and drop, only on the deals board (after react: a group takes in what its modules
            // import that no earlier group has taken, and the entry would then load it).
            { name: 'dnd', test: /node_modules[\\/]@dnd-kit[\\/]/ },
            // Markdown, only in the timeline's notes, with the parser it brings (unified, micromark, …).
            { name: 'markdown', test: /node_modules[\\/]react-markdown[\\/]/ },
            {
              name: 'i18n',
              test: /node_modules[\\/](i18next|react-i18next|i18next-icu|intl-messageformat|@formatjs)[\\/]/,
            },
            // The design system's libraries (docs/proposals/design-system.md §4): the Radix primitives
            // and what they bring (positioning, focus and scroll lock), icons and the palette (cmdk: the
            // shell's, on every page).
            {
              name: 'ui',
              test: /node_modules[\\/](@radix-ui|@floating-ui|react-remove-scroll|react-remove-scroll-bar|react-style-singleton|use-callback-ref|use-sidecar|aria-hidden|get-nonce|detect-node-es|tslib|lucide-react|cmdk)[\\/]/,
            },
            { name: 'vendor', test: /node_modules[\\/]/ },
          ],
        },
      },
    },
  },
  server: {
    proxy: { '/v1': 'http://localhost:8080' },
  },
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: ['src/test/setup.ts'],
    // The browser suite (e2e/) is Playwright's, run against the Compose stack by make e2e.
    exclude: [...configDefaults.exclude, 'e2e/**'],
    restoreMocks: true,
    // Well above findBy's and waitFor's 5 s (src/test/setup.ts), so a slow wait fails with Testing
    // Library's message and DOM, not Vitest's bare timeout, and render and a second wait still fit.
    testTimeout: 15_000,
    // Stylesheets stay out of the tests, except their raw text, which the token tests read
    // (src/ui/theme/tokens.test.ts, contrast.test.ts); otherwise Vitest hands ?raw an empty string.
    css: { include: [/\.css\?raw$/] },
    coverage: {
      provider: 'v8',
      include: ['src/**/*.{ts,tsx}'],
      exclude: [
        'src/**/*.test.{ts,tsx}',
        'src/test/**',
        'src/api/generated/**',
        'src/main.tsx',
        'src/vite-env.d.ts',
      ],
      reporter: ['text-summary', 'text'],
      thresholds: { lines: 80, statements: 80 },
    },
  },
});
