// Global search in the command palette (docs/proposals/crm-core.md §3.5, docs/SPEC.md R-5.1.16): as one
// types in the palette, the people, organisations and deals that match (GET /v1/search, asked once
// typing pauses for 150 ms) join its commands, grouped by kind; Enter or a click opens the record.
//
// The palette (ui/command) owns its search field and offers screens only its command registry, so this
// follows what is typed by listening to the field's input events. Each result of the answer for what is
// typed carries that text as a word it is found by: the palette ranks by its own matching, and the
// server's matches (a near spelling, an email) would otherwise be hidden by it.
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useRouter } from '../../app/router';
import { Icon } from '../../ui/base';
import { useRegisterCommands, type CommandItem } from '../../ui/command';
import { contactPath } from '../contacts/api';
import { dealPath } from '../deals/api';
import { SEARCH_DEBOUNCE_MS, useDebounced } from '../records/useDebounced';
import { DealsGlyph, OrganisationsGlyph } from '../shell/glyphs';
import { searchTerm, useSearch } from './api';

/** The palette's search field (cmdk marks its root; ui/command's provider finds it the same way). */
const PALETTE_FIELD = '[cmdk-root] input';

/**
 * What is typed in the palette's search field: follows its input events, and starts again from the
 * field's own value whenever it gets the focus (the palette opening empty).
 */
export function usePaletteText(): string {
  const [text, setText] = useState('');
  useEffect(() => {
    const follow = (event: Event) => {
      const field = event.target;
      if (field instanceof HTMLInputElement && field.matches(PALETTE_FIELD)) setText(field.value);
    };
    document.addEventListener('input', follow, true);
    document.addEventListener('focusin', follow, true);
    return () => {
      document.removeEventListener('input', follow, true);
      document.removeEventListener('focusin', follow, true);
    };
  }, []);
  return text;
}

/** Registers the palette's search results; renders nothing. Needs a CommandProvider above. */
export function SearchPalette() {
  const { t } = useTranslation('search');
  const { navigate } = useRouter();
  const typed = usePaletteText();
  const now = searchTerm(typed);
  const term = useDebounced(now, SEARCH_DEBOUNCE_MS);
  const found = useSearch(term);
  // Nothing shows for an empty field, whatever was found for the last term.
  const answer = now === '' ? undefined : found.data;
  // Only an answer for exactly what is typed carries it as a word it is found by. An earlier answer, kept
  // while the next is on its way (or typing pauses), is left to the palette's own matching: otherwise it
  // would match whatever is typed now, and Enter could open a record that has nothing to do with it.
  const typedWord = useMemo(
    () => (!found.isPlaceholderData && term === now ? [now] : []),
    [found.isPlaceholderData, term, now],
  );

  const people = useMemo<CommandItem[]>(
    () =>
      (answer?.people ?? []).map((p) => ({
        id: p.id,
        label: p.name,
        keywords: [...typedWord, ...(p.email === undefined ? [] : [p.email])],
        icon: <Icon.User size={16} />,
        run: () => {
          navigate(contactPath('person', p.id));
        },
      })),
    [answer, typedWord, navigate],
  );
  const organisations = useMemo<CommandItem[]>(
    () =>
      (answer?.organisations ?? []).map((o) => ({
        id: o.id,
        label: o.name,
        keywords: [...typedWord, ...(o.domain === undefined ? [] : [o.domain])],
        icon: <OrganisationsGlyph />,
        run: () => {
          navigate(contactPath('organisation', o.id));
        },
      })),
    [answer, typedWord, navigate],
  );
  const deals = useMemo<CommandItem[]>(
    () =>
      (answer?.deals ?? []).map((d) => ({
        id: d.id,
        label:
          d.status === 'open'
            ? d.title
            : t('palette.closedDeal', { title: d.title, status: t(`deals:status.${d.status}`) }),
        keywords: typedWord,
        icon: <DealsGlyph />,
        run: () => {
          navigate(dealPath(d.id));
        },
      })),
    [answer, typedWord, navigate, t],
  );
  useRegisterCommands(t('palette.people'), people);
  useRegisterCommands(t('palette.organisations'), organisations);
  useRegisterCommands(t('palette.deals'), deals);
  return null;
}
