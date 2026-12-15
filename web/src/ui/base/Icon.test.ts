// docs/SPEC.md "Architecture" (web): icons are lucide-react, imported only through Icon.tsx, the one place
// to swap the set (docs/proposals/design-system.md §3.2). Every other source file imports them from there.
const sources = import.meta.glob<string>('/src/**/*.{ts,tsx}', {
  query: '?raw',
  import: 'default',
  eager: true,
});

const lucideImport = new RegExp(String.raw`(from|import)\s*\(?\s*['"]lucide-react(/[^'"]*)?['"]`);

describe('lucide-react', () => {
  it('is imported only by Icon.tsx', () => {
    const importers = Object.entries(sources)
      .filter(([, source]) => lucideImport.test(source))
      .map(([path]) => path);
    expect(importers).toEqual(['/src/ui/base/Icon.tsx']);
  });

  it('would catch a direct import in any form', () => {
    for (const line of [
      "import { X } from 'lucide-react';",
      'import { X } from "lucide-react/dist/esm/icons/x";',
      "export { X } from 'lucide-react';",
      "const m = await import('lucide-react');",
      "import 'lucide-react';",
    ]) {
      expect(lucideImport.test(line), line).toBe(true);
    }
    expect(lucideImport.test("import { Check } from './Icon';")).toBe(false);
  });
});
