// R-5.1.6: screens are built from the design system. ESLint refuses a raw <button>, <input>, <select>,
// <textarea> or <table> in src/features/, naming the component to use; the design system's own folders
// (src/ui/) may use them. This runs the project's own config, so a broken selector, a narrowed glob or a
// later block switching the rule off fails here rather than leaving the gate green.
import { ESLint } from 'eslint';

const raw = ['button', 'input', 'select', 'textarea', 'table'] as const;

// Linted as the text of files that exist, so the type-aware rules' project service knows them.
const FEATURE = 'src/features/members/Members.tsx';
const UI = 'src/ui/base/Button.tsx';

const snippet = `export function Probe() {
  return (
    <div>
      <button type="button">a</button>
      <input />
      <select />
      <textarea />
      <table />
    </div>
  );
}
`;

async function refusals(filePath: string): Promise<string[]> {
  const [result] = await new ESLint().lintText(snippet, { filePath });
  return (result?.messages ?? []).filter((m) => m.ruleId === 'no-restricted-syntax').map((m) => m.message);
}

describe('the features lint rule (R-5.1.6)', () => {
  it('refuses each raw control in features, naming what to use', { timeout: 60_000 }, async () => {
    const messages = await refusals(FEATURE);
    expect(messages).toHaveLength(raw.length);
    for (const element of raw) {
      expect(messages).toContainEqual(
        expect.stringMatching(new RegExp(`^No raw <${element}> in features: use .+\\.$`)),
      );
    }
  });

  it('lets the design system use them', { timeout: 60_000 }, async () => {
    expect(await refusals(UI)).toEqual([]);
  });
});
