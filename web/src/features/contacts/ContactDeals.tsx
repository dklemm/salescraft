// The deals a person is on, or an organisation's (docs/SPEC.md R-5.1.10): title linked to the deal's
// page, its status and value in its currency. Every open deal comes first; the closed ones follow a
// page at a time, newest first as the API lists them (R-3.6.8), with "Show more".
import { useTranslation } from 'react-i18next';

import { Link, pathOf } from '../../app/router';
import { Badge, Button, type BadgeTone } from '../../ui/base';
import { ErrorMessage } from '../../ui/messages';
import { MoneyValue } from '../records/CustomFieldValue';
import { useContactDeals, type ContactKind } from './api';
import styles from './Contacts.module.css';

const statusTone: Record<'open' | 'won' | 'lost', BadgeTone> = {
  open: 'neutral',
  won: 'success',
  lost: 'danger',
};

export function ContactDeals({ kind, id }: { kind: ContactKind; id: string }) {
  const { t } = useTranslation('shell');
  const { open, closed } = useContactDeals(kind, id);
  const rows = [...(open.data ?? []), ...(closed.data?.pages.flatMap((p) => p.rows) ?? [])];
  const error = open.error ?? closed.error;
  const settled = open.isSuccess && closed.isSuccess;
  return (
    <section aria-labelledby="contact-deals" className={styles['panel']}>
      <h2 id="contact-deals" className={styles['panelTitle']}>
        {t('contacts.deals.title')}
      </h2>
      {error !== null ? <ErrorMessage error={error} /> : null}
      {open.isPending || closed.isPending ? <p className={styles['muted']}>{t('common:loading')}</p> : null}
      {settled && rows.length === 0 && !closed.hasNextPage ? (
        <p className={styles['muted']}>{t('contacts.deals.none')}</p>
      ) : null}
      <ul className={styles['list']}>
        {rows.map((d) => (
          <li key={d.id} className={styles['item']}>
            <span className={styles['itemText']}>
              <Link to={pathOf('/deals/:id', { id: d.id })} className={styles['link']}>
                {d.title}
              </Link>
              <span className={styles['muted']}>
                <MoneyValue amountMinor={d.valueMinor} currency={d.currency} />
              </span>
            </span>
            <Badge tone={statusTone[d.status]}>{t(`contacts.deals.status.${d.status}`)}</Badge>
          </li>
        ))}
      </ul>
      {closed.hasNextPage ? (
        <div className={styles['more']}>
          <Button
            loading={closed.isFetchingNextPage}
            onClick={() => {
              void closed.fetchNextPage();
            }}
          >
            {t('contacts.showMore')}
          </Button>
        </div>
      ) : null}
    </section>
  );
}
