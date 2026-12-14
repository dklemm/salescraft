// Strict lint for the SPA: typescript-eslint's strict-type-checked and stylistic-type-checked sets,
// the React hooks rules and jsx-a11y's strict set. Never weakened to make code pass (CLAUDE.md).
import js from '@eslint/js';
import { defineConfig } from 'eslint/config';
import jsxA11y from 'eslint-plugin-jsx-a11y';
import reactHooks from 'eslint-plugin-react-hooks';
import globals from 'globals';
import tseslint from 'typescript-eslint';

export default defineConfig(
  { ignores: ['dist/', 'coverage/', 'report/', 'node_modules/', 'src/api/generated/'] },
  js.configs.recommended,
  tseslint.configs.strictTypeChecked,
  tseslint.configs.stylisticTypeChecked,
  {
    languageOptions: {
      parserOptions: { projectService: true, tsconfigRootDir: import.meta.dirname },
      globals: { ...globals.browser },
    },
    linterOptions: { reportUnusedDisableDirectives: 'error' },
  },
  {
    files: ['src/**/*.{ts,tsx}'],
    ...reactHooks.configs.flat['recommended-latest'],
  },
  {
    files: ['src/**/*.tsx'],
    ...jsxA11y.flatConfigs.strict,
  },
  {
    rules: {
      'no-console': 'error',
      eqeqeq: 'error',
    },
  },
  {
    // This file is JavaScript outside the TypeScript project, and its plugins ship no types: the
    // type-aware rules cannot read it (typescript-eslint's documented setup for config files).
    files: ['eslint.config.js'],
    extends: [tseslint.configs.disableTypeChecked],
    languageOptions: { globals: { ...globals.node } },
  },
);
