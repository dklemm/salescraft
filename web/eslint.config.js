// Strict lint for the SPA: typescript-eslint's strict-type-checked and stylistic-type-checked sets,
// the React hooks rules and jsx-a11y's strict set. Never weakened to make code pass (CLAUDE.md).
import js from '@eslint/js';
import { defineConfig } from 'eslint/config';
import jsxA11y from 'eslint-plugin-jsx-a11y';
import reactHooks from 'eslint-plugin-react-hooks';
import globals from 'globals';
import tseslint from 'typescript-eslint';

export default defineConfig(
  { ignores: ['dist/', 'coverage/', 'report/', 'node_modules/', 'src/api/generated/', 'e2e/results/'] },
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
    // Screens are built from the design system (docs/SPEC.md R-5.1.6): no raw controls or tables in
    // features, each refusal naming the component to use instead.
    files: ['src/features/**/*.tsx'],
    rules: {
      'no-restricted-syntax': [
        'error',
        ...[
          ['button', 'Button or IconButton (ui/base), or a Menu item'],
          ['input', 'TextInput, PasswordInput, Checkbox, RadioGroup or Switch (ui/base) in a FormField'],
          ['select', 'Select (ui/base) in a FormField'],
          ['textarea', 'Textarea (ui/base) in a FormField'],
          ['table', 'Table (ui/data)'],
        ].map(([element, instead]) => ({
          selector: `JSXOpeningElement[name.name='${element}']`,
          message: `No raw <${element}> in features: use ${instead}.`,
        })),
      ],
    },
  },
  {
    // The browser suite (e2e/) runs in Node and drives the browser: both sets of globals.
    files: ['e2e/**/*.ts'],
    languageOptions: { globals: { ...globals.browser, ...globals.node } },
  },
  {
    // This file is JavaScript outside the TypeScript project, and its plugins ship no types: the
    // type-aware rules cannot read it (typescript-eslint's documented setup for config files).
    files: ['eslint.config.js'],
    extends: [tseslint.configs.disableTypeChecked],
    languageOptions: { globals: { ...globals.node } },
  },
);
