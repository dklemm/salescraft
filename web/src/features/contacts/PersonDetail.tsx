// A person's page (docs/SPEC.md R-5.1.10): their emails, phones and title, the organisations they work
// for, their relationships per line, their deals and their timeline.
import { useTranslation } from 'react-i18next';

import type { Me } from '../../api/client';
import { formatList } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { EmptyState } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { ApiError } from '../../api/client';
import { Link } from '../../app/router';
import { usePerson } from './api';
import { ContactPage } from './ContactPage';
import styles from './Contacts.module.css';
import { Links, organisationRows } from './Links';

export function PersonDetail({ me, id }: { me: Me; id: string }) {
  const { t } = useTranslation('shell');
  const { locale } = useLocale();
  const person = usePerson(id);
  if (person.isPending) return <p className={styles['muted']}>{t('common:loading')}</p>;
  if (person.isError) {
    return person.error instanceof ApiError && person.error.status === 404 ? (
      <EmptyState
        title={t('contacts.page.personMissing')}
        description={t('contacts.page.missingText')}
        action={
          <Link to="/people" className={styles['link']}>
            {t('contacts.page.toPeople')}
          </Link>
        }
      />
    ) : (
      <ErrorMessage error={person.error} />
    );
  }
  const p = person.data;
  const main = p.organisations.find((o) => o.primary) ?? p.organisations[0];
  const description = [p.title, main?.name].filter((x) => x !== undefined && x !== '').join(' · ');
  const none = t('common:records.empty');
  return (
    <ContactPage
      kind="person"
      record={p}
      me={me}
      description={description === '' ? undefined : description}
      outreach={p.outreach}
      email={p.emails[0]}
      details={[
        {
          key: 'emails',
          term: t('contacts.page.emails'),
          details:
            p.emails.length === 0
              ? none
              : p.emails.map((e) => (
                  <a key={e} href={`mailto:${e}`} className={styles['link']}>
                    {e}{' '}
                  </a>
                )),
        },
        {
          key: 'phones',
          term: t('contacts.page.phones'),
          details:
            p.phones.length === 0
              ? none
              : formatList(
                  locale,
                  p.phones.map((x) =>
                    x.label === undefined || x.label === '' ? x.number : `${x.number} (${x.label})`,
                  ),
                ),
        },
        { key: 'title', term: t('contacts.form.title'), details: p.title ?? none },
      ]}
      links={
        <Links
          kind="person"
          recordId={p.id}
          version={p.version}
          rows={organisationRows(p.id, p.organisations)}
          readOnly={p.deletedAt !== undefined}
        />
      }
    />
  );
}
