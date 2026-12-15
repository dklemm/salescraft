// Quick add (docs/proposals/crm-core.md §3.5, docs/SPEC.md R-5.1.16): "New deal", "New person", "New
// organization" and "New activity" from anywhere: in the palette, on `c` then `d`, `p`, `o` or `a`, and
// from any screen that asks (Today's first-run checklist). The shell holds one provider; each opening
// starts afresh (the dialog is keyed by it).
import { createContext, use, useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import type { Me } from '../../api/client';
import { useRegisterCommands, type CommandItem } from '../../ui/command';
import { NewContact } from '../contacts/NewContact';
import { useDefaultCurrency } from '../contacts/useDefaultCurrency';
import { useSelectedLine } from '../shell/selectedLine';
import { QuickActivity } from './QuickActivity';
import { QuickDeal } from './QuickDeal';

export type QuickKind = 'deal' | 'person' | 'organisation' | 'activity';

/** The kinds in the order the palette lists them, each with the letter after `c` that opens it. */
export const QUICK_ADD: readonly { kind: QuickKind; key: string }[] = [
  { kind: 'deal', key: 'd' },
  { kind: 'person', key: 'p' },
  { kind: 'organisation', key: 'o' },
  { kind: 'activity', key: 'a' },
];

const QuickAddContext = createContext<((kind: QuickKind) => void) | null>(null);

/** Opens a quick-add dialog. Needs a QuickAddProvider above. */
export function useQuickAdd(): (kind: QuickKind) => void {
  const open = use(QuickAddContext);
  if (open === null) throw new Error('useQuickAdd needs a QuickAddProvider above it');
  return open;
}

interface Opening {
  kind: QuickKind;
  open: boolean;
  session: number;
}

/** The quick-add commands and dialogs for everything inside. Needs a CommandProvider and toasts above. */
export function QuickAddProvider({ me, children }: { me: Me; children: ReactNode }) {
  const { t } = useTranslation('search');
  const [opening, setOpening] = useState<Opening | null>(null);
  const show = useMemo(
    () => (kind: QuickKind) => {
      setOpening((o) => ({ kind, open: true, session: (o?.session ?? 0) + 1 }));
    },
    [],
  );
  const commands = useMemo<CommandItem[]>(
    () =>
      QUICK_ADD.map(({ kind, key }) => ({
        id: kind,
        label: t(`quickAdd.${kind}`),
        keywords: [t('quickAdd.keyword')],
        shortcut: ['c', key],
        run: () => {
          show(kind);
        },
      })),
    [t, show],
  );
  useRegisterCommands(t('quickAdd.heading'), commands);
  return (
    <QuickAddContext value={show}>
      {children}
      {opening === null ? null : (
        <QuickDialog
          key={opening.session}
          kind={opening.kind}
          me={me}
          open={opening.open}
          onOpenChange={(open) => {
            setOpening((o) => (o === null ? o : { ...o, open }));
          }}
        />
      )}
    </QuickAddContext>
  );
}

function QuickDialog({
  kind,
  me,
  open,
  onOpenChange,
}: {
  kind: QuickKind;
  me: Me;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const currency = useDefaultCurrency();
  const { line } = useSelectedLine();
  switch (kind) {
    case 'person':
    case 'organisation':
      return <NewContact kind={kind} me={me} open={open} onOpenChange={onOpenChange} currency={currency} />;
    case 'deal':
      return <QuickDeal me={me} line={line} open={open} onOpenChange={onOpenChange} />;
    case 'activity':
      return <QuickActivity me={me} open={open} onOpenChange={onOpenChange} />;
  }
}
