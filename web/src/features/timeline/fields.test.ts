// docs/SPEC.md R-3.7.9: the timeline names every field a person's, an organisation's, a relationship's
// or a deal's command records in its changes, in the reader's language. The field names are read from
// the server's commands themselves (server/internal/contact and deal), so a new field without a label
// in the catalogue fails here rather than showing its API name to people. The other locales have the
// same keys as en-US (src/i18n/catalogues.test.ts).
import en from '../../i18n/locales/en-US/common.json';

const sources = import.meta.glob<string>(
  ['../../../../server/internal/contact/*.go', '../../../../server/internal/deal/*.go', '!**/*_test.go'],
  { query: '?raw', import: 'default', eager: true },
);

/** The prefixes of fields named by data: a custom field's key, a person's id, a motion field. */
const PREFIXES = ['custom.', 'people.', 'motion.'];

/** The field names the commands record: `AddChange(changes, "title", …)`, `Field: "tags"`, …. */
function changeFields(): Set<string> {
  const out = new Set<string>();
  for (const code of Object.values(sources)) {
    for (const m of code.matchAll(/\w*Change\(\s*[^,()]+,\s*"([A-Za-z.]+)"/g)) out.add(m[1] ?? '');
    for (const m of code.matchAll(/\bField:\s*"([A-Za-z.]+)"/g)) out.add(m[1] ?? '');
  }
  return out;
}

/** The motion fields, from the json tags of the server's Motion struct. */
function motionFields(): string[] {
  const code = Object.values(sources).find((c) => c.includes('type Motion struct')) ?? '';
  const body = /type Motion struct \{([^}]*)\}/.exec(code)?.[1] ?? '';
  return [...body.matchAll(/json:"(\w+)/g)].map((m) => m[1] ?? '');
}

function has(path: string): boolean {
  let node: unknown = en.timeline.fields;
  for (const part of path.split('.')) {
    if (typeof node !== 'object' || node === null || !(part in node)) return false;
    node = (node as Record<string, unknown>)[part];
  }
  return typeof node === 'string';
}

describe('timeline field names (R-3.7.9)', () => {
  it('reads the server’s commands', () => {
    expect(Object.keys(sources).length).toBeGreaterThan(5);
    const fields = changeFields();
    for (const known of [
      'name',
      'deletedAt',
      'organisations',
      'organisationId',
      'rank',
      'motion.',
      'people.',
    ]) {
      expect(fields, known).toContain(known);
    }
    expect(motionFields()).toContain('feeType');
  });

  it('has a label for every field the commands record', () => {
    const missing = [...changeFields()].filter((f) => !f.endsWith('.') && !has(f));
    expect(missing).toEqual([]);
  });

  it('knows every prefix the commands record, and labels every motion field', () => {
    const prefixes = [...changeFields()].filter((f) => f.endsWith('.'));
    expect(prefixes.filter((p) => !PREFIXES.includes(p))).toEqual([]);
    expect(motionFields().filter((f) => !has(`motion.${f}`))).toEqual([]);
  });
});
