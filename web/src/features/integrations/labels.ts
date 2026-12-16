// Settings › Integrations' names for signal types and PQL conditions in the reader's language, and the
// refusals of the PQL rule commands (docs/SPEC.md R-3.10.8) as messages.
import { useTranslation } from 'react-i18next';

import { useLocale } from '../../i18n/useLocale';
import type { Messages } from '../../ui/messages';
import { isSignalType, type PqlCondition } from './pql';

/** The refusals of the PQL rule commands (R-3.10.8), for a person. */
export function useRuleErrors(): Messages {
  const { t } = useTranslation('integrations');
  return {
    invalid_input: t('rules.errors.invalid'),
    product_archived: t('keys.errors.productArchived'),
    product_not_found: t('keys.errors.productGone'),
    business_line_archived: t('errors.lineArchived'),
    pql_rule_not_found: t('rules.errors.gone'),
    pql_rule_deleted: t('rules.errors.gone'),
    version_conflict: t('rules.errors.conflict'),
  };
}

/** A signal type for a person: the built-in ones by their names, a product's own as it sent it. */
export function useSignalTypeLabel(): (type: string) => string {
  const { t } = useTranslation('integrations');
  return (type) => (isSignalType(type) ? t(`signal.${type}`) : t('signal.custom', { type }));
}

/** A rule's conditions in a sentence: "Activated and Used the product with seats at least 3". */
export function useConditionsText(): (conditions: readonly PqlCondition[]) => string {
  const { t } = useTranslation('integrations');
  const { locale } = useLocale();
  const typeLabel = useSignalTypeLabel();
  const list = new Intl.ListFormat(locale, { type: 'conjunction' });
  return (conditions) =>
    list.format(
      conditions.map((c) => {
        const type = typeLabel(c.type);
        switch (c.kind) {
          case 'event':
            return t('rules.summary.event', { type });
          case 'property_at_least':
            return t('rules.summary.property', { type, property: c.property ?? '', value: c.value ?? '' });
          case 'count_at_least':
            return t('rules.summary.count', { type, count: c.count ?? 0, days: c.withinDays ?? 0 });
        }
      }),
    );
}
