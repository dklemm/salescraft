import { useTranslation } from 'react-i18next';

import type { Role, Schemas } from '../../api/client';
import { formatList } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';

/**
 * A role's name, and an access as words: "All business lines", "No business lines", or the lines' names
 * as a list.
 */
export function useLabels() {
  const { t } = useTranslation('common');
  const { locale } = useLocale();
  return {
    role: (role: Role) => t(`roles.${role}`),
    access: (access: Schemas['Access'], lines: readonly Schemas['BusinessLine'][]) => {
      if (access.allLines) return t('access.allLines');
      if (access.businessLines.length === 0) return t('access.noLines');
      const names = access.businessLines.map((id) => lines.find((l) => l.id === id)?.name);
      if (names.every((n) => n !== undefined)) return formatList(locale, names);
      // Lines the reader may not see have no name for them.
      return t('access.lineCount', { count: access.businessLines.length });
    },
  };
}

export const ROLES: readonly Role[] = ['owner', 'admin', 'member'];

/** The roles the reader may give: only an owner gives the owner role (R-2.2, R-4.5.12). */
export function rolesFor(me: Role): readonly Role[] {
  return me === 'owner' ? ROLES : ROLES.filter((r) => r !== 'owner');
}
