// The names of the contact screens' kinds of things in the reader's language, the countries a record
// may have, and the refusals of the contact commands for a person (docs/SPEC.md §3.3).
import { useTranslation } from 'react-i18next';

import type { Locale } from '../../i18n/locales';
import type { Messages } from '../../ui/messages';
import type { ContactBasis, OrganisationSize, RelationshipStatus } from './api';

const LETTERS = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ';

/**
 * Codes ISO 3166-1 leaves to its users (AA, QM–QZ, XA–XZ, ZZ): never a country, though Intl may name
 * some of them (XK, the EU's QU).
 */
function userAssigned(code: string): boolean {
  const [a = '', b = ''] = code;
  return code === 'AA' || code === 'ZZ' || a === 'X' || (a === 'Q' && b >= 'M');
}

/**
 * Codes ISO 3166-1 reserves exceptionally or transitionally, or that name no country (the EU, the
 * Eurozone, the UN, Ascension, Sark, the Canary Islands and the like): Intl names them, the server's list
 * of officially assigned codes does not hold them, so it would refuse them.
 */
const NOT_ASSIGNED: ReadonlySet<string> = new Set([
  'AC',
  'CP',
  'CQ',
  'DG',
  'EA',
  'EU',
  'EZ',
  'IC',
  'TA',
  'UN',
]);

const countryCache = new Map<Locale, readonly { code: string; name: string }[]>();

/**
 * Whether the code is a region's own, not a deprecated alias Intl still names (DD for DE, FX for FR, UK
 * for GB, SU for RU): an alias would list the country twice, by the same name, under a code the server
 * does not know.
 */
function canonical(code: string): boolean {
  try {
    return Intl.getCanonicalLocales(`und-${code}`)[0] === `und-${code}`;
  } catch {
    return false;
  }
}

/**
 * The regions the platform's Intl names, as two-letter codes with their names in the locale, by name.
 * The country list itself is the server's (it refuses a code it does not know); it is not re-typed
 * here (E2), so the choice is what the browser knows.
 */
export function countries(locale: Locale): readonly { code: string; name: string }[] {
  const cached = countryCache.get(locale);
  if (cached) return cached;
  const names = new Intl.DisplayNames([locale], { type: 'region', fallback: 'none' });
  const found: { code: string; name: string }[] = [];
  for (const a of LETTERS) {
    for (const b of LETTERS) {
      const code = a + b;
      if (userAssigned(code) || NOT_ASSIGNED.has(code) || !canonical(code)) continue;
      let name: string | undefined;
      try {
        name = names.of(code);
      } catch {
        name = undefined;
      }
      if (name !== undefined && name !== code) found.push({ code, name });
    }
  }
  const collator = new Intl.Collator(locale);
  found.sort((x, y) => collator.compare(x.name, y.name));
  countryCache.set(locale, found);
  return found;
}

/** The names of statuses, contact bases and sizes. */
export function useContactLabels() {
  const { t } = useTranslation('shell');
  return {
    status: (status: RelationshipStatus) => t(`contacts.statuses.${status}`),
    basis: (basis: ContactBasis) => t(`contacts.bases.${basis}`),
    size: (size: OrganisationSize) => t('contacts.size', { size }),
  };
}

/** The refusals of the contact commands (docs/SPEC.md R-3.3.1 to R-3.3.8), for a person. */
export function useContactErrors(): Messages {
  const { t } = useTranslation('shell');
  return {
    invalid_input: t('common:errors.invalidInput'),
    person_not_found: t('contacts.errors.gone'),
    organisation_not_found: t('contacts.errors.gone'),
    relationship_not_found: t('contacts.errors.gone'),
    person_deleted: t('contacts.errors.personDeleted'),
    organisation_deleted: t('contacts.errors.organisationDeleted'),
    person_merged: t('contacts.errors.merged'),
    organisation_merged: t('contacts.errors.merged'),
    person_email_taken: t('contacts.errors.emailTaken'),
    organisation_domain_taken: t('contacts.errors.domainTaken'),
    relationship_exists: t('contacts.errors.relationshipExists'),
    business_line_archived: t('contacts.errors.lineArchived'),
    business_line_forbidden: t('contacts.errors.lineForbidden'),
    owner_not_member: t('contacts.errors.owner'),
    owner_no_line_access: t('contacts.errors.owner'),
  };
}
