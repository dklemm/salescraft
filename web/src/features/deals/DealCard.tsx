// What a deal shows on its board card and beside it in the list (docs/proposals/crm-core.md §3.5,
// docs/SPEC.md R-3.6.11): title, organisation, value, owner, the next-activity chip (overdue in the
// danger colour, today, upcoming, or a warning "No next activity") and the rotting marker. Text says what
// each flag means; the colour only supports it.
import { useTranslation } from 'react-i18next';

import { useLocale } from '../../i18n/useLocale';
import { Avatar, Badge } from '../../ui/base';
import { MoneyValue } from '../records/CustomFieldValue';
import { formatDue } from '../timeline/labels';
import type { Deal } from './api';
import styles from './Deals.module.css';

/** The next-activity chip and the rotting marker of an open deal; nothing for a closed one. */
export function DealFlags({ deal }: { deal: Deal }) {
  const { t } = useTranslation('deals');
  const { locale } = useLocale();
  if (deal.status !== 'open') return null;
  const next = deal.nextActivity;
  let chip = null;
  if (next !== undefined) {
    const when = formatDue(locale, next);
    if (next.due === 'overdue') chip = <Badge tone="danger">{t('flags.overdue', { when })}</Badge>;
    else if (next.due === 'today') chip = <Badge tone="accent">{t('flags.today')}</Badge>;
    else chip = <Badge tone="neutral">{t('flags.upcoming', { when })}</Badge>;
  } else if (deal.nextActivityMissing) {
    chip = <Badge tone="warning">{t('flags.noNext')}</Badge>;
  }
  return (
    <span className={styles['flags']}>
      {chip}
      {deal.rotting ? <Badge tone="danger">{t('flags.rotting', { count: deal.idleDays })}</Badge> : null}
    </span>
  );
}

/** A deal's card on the board: no controls of its own (the card is the button). */
export function DealCardContent({ deal, owner }: { deal: Deal; owner: string | undefined }) {
  return (
    <span className={styles['card']}>
      <span className={styles['cardTitle']}>{deal.title}</span>
      {deal.organisationName === undefined ? null : (
        <span className={styles['muted']}>{deal.organisationName}</span>
      )}
      <span className={styles['cardRow']}>
        <span className={styles['value']}>
          <MoneyValue amountMinor={deal.valueMinor} currency={deal.currency} />
        </span>
        {owner === undefined ? null : <Avatar name={owner} size="sm" />}
      </span>
      <DealFlags deal={deal} />
    </span>
  );
}
