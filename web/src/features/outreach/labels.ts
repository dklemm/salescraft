// How the outreach screens name things in the reader's language (docs/SPEC.md R-5.1.25): channels,
// contact bases and statuses (the words the lists and contact screens use), countries by
// Intl.DisplayNames, what a rule applies to in plain words, and a rule's explanation: the catalogue's for
// a rule the CRM ships (by its key), else the server's, which an admin wrote (data, shown as text).
import { useTranslation } from 'react-i18next';

import { countryName, formatList } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import type { Messages } from '../../ui/messages';
import type { Basis, Channel, Rule } from './api';

type Status = Rule['statuses'][number];

export function useOutreachLabels() {
  const { t, i18n } = useTranslation('outreach');
  const { locale } = useLocale();
  const channel = (c: Channel) => t(`lists:channel.${c}`);
  const basis = (b: Basis) => t(`shell:contacts.bases.${b}`);
  const status = (s: Status) => t(`shell:contacts.statuses.${s}`);
  const country = (code: string) => countryName(locale, code);
  const countries = (codes: readonly string[]) => formatList(locale, codes.map(country));
  return {
    channel,
    basis,
    status,
    country,
    countries,
    /**
     * Why a rule denies: the catalogue's words for a rule the CRM ships, by its key, else the
     * explanation the server gives (a workspace rule's, as an admin wrote it), else that there is none.
     */
    explanation: (rule: string, given?: string) => {
      const key = `rules.${rule}`;
      if (i18n.exists(key, { ns: 'outreach' })) return t(key);
      return given === undefined || given.trim() === '' ? t('noExplanation') : given;
    },
    /** What a rule applies to, part by part: channels, bases or statuses, and where. */
    covers: (r: Pick<Rule, 'channels' | 'bases' | 'statuses' | 'jurisdiction' | 'countries'>): string[] => [
      r.channels.length === 0 ? t('covers.everyChannel') : formatList(locale, r.channels.map(channel)),
      ...(r.statuses.length > 0
        ? [formatList(locale, r.statuses.map(status))]
        : [r.bases.length === 0 ? t('covers.everyBasis') : formatList(locale, r.bases.map(basis))]),
      r.jurisdiction === 'any'
        ? t('covers.everywhere')
        : r.jurisdiction === 'unverified'
          ? t('covers.unverified')
          : countries(r.countries),
    ],
  };
}

/** The refusals of the outreach commands the screens can meet, by code. */
export function useOutreachErrors(): Messages {
  const { t } = useTranslation('outreach');
  return {
    invalid_input: t('common:errors.invalidInput'),
    outreach_country_verified: t('errors.countryVerified'),
    outreach_country_not_verified: t('errors.countryNotVerified'),
    outreach_rule_key_taken: t('errors.keyTaken'),
    outreach_rule_not_found: t('errors.ruleGone'),
    outreach_draft_not_found: t('errors.draftGone'),
    outreach_draft_sent: t('errors.draftSent'),
    outreach_draft_discarded: t('errors.draftDiscarded'),
    outreach_draft_mismatch: t('errors.draftChanged'),
    version_conflict: t('errors.draftChanged'),
    outreach_override_reason_required: t('errors.reasonRequired'),
    outreach_override_reason_too_long: t('errors.reasonTooLong', { max: 1000 }),
  };
}
