// docs/SPEC.md (the kanban paragraph) and the decision docs/decisions/2026-12-15-kanban-primitives-dnd-kit-for-the-pointer-only-keyboard-move.md
// say web/src/ui/kanban/ is the only code that imports dnd-kit, so a swap of the library touches it
// alone. Every other source file uses the board through ./index.
const sources = import.meta.glob<string>('/src/**/*.{ts,tsx}', {
  query: '?raw',
  import: 'default',
  eager: true,
});

const dndKitImport = new RegExp(String.raw`(from|import)\s*\(?\s*['"]@dnd-kit/`);

describe('@dnd-kit', () => {
  it('is imported only under web/src/ui/kanban/', () => {
    const importers = Object.entries(sources)
      .filter(([, source]) => dndKitImport.test(source))
      .map(([path]) => path);
    expect(importers.length).toBeGreaterThan(0);
    expect(importers.filter((path) => !path.startsWith('/src/ui/kanban/'))).toEqual([]);
  });

  it('would catch a direct import in any form', () => {
    for (const line of [
      "import { useDroppable } from '@dnd-kit/core';",
      'import { useSortable } from "@dnd-kit/sortable";',
      "export { DndContext } from '@dnd-kit/core';",
      "const m = await import('@dnd-kit/utilities');",
      "import '@dnd-kit/core';",
    ]) {
      expect(dndKitImport.test(line), line).toBe(true);
    }
    expect(dndKitImport.test("import { Board } from '../ui/kanban';")).toBe(false);
  });
});
