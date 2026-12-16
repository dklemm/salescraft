// An organisation's page (docs/SPEC.md R-5.1.10): its domains, address, size and industry, the people
// who work for it, its relationships per line, its deals and its timeline.
import { useTranslation } from 'react-i18next';

import { ApiError, type Me } from '../../api/client';
import { Link } from '../../app/router';
import { EmptyState } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { useOrganisation } from './api';
import { ContactPage } from './ContactPage';
import styles from './Contacts.module.css';
import { useContactLabels } from './labels';
import { Links, peopleRows } from './Links';

export function OrganisationDetail({ me, id }: { me: Me; id: string }) {
  const { t } = useTranslation('shell');
  const labels = useContactLabels();
  const organisation = useOrganisation(id);
  if (organisation.isPending) return <p className={styles['muted']}>{t('common:loading')}</p>;
  if (organisation.isError) {
    return organisation.error instanceof ApiError && organisation.error.status === 404 ? (
      <EmptyState
        title={t('contacts.page.organisationMissing')}
        description={t('contacts.page.missingText')}
        action={
          <Link to="/organisations" className={styles['link']}>
            {t('contacts.page.toOrganisations')}
          </Link>
        }
      />
    ) : (
      <ErrorMessage error={organisation.error} />
    );
  }
  const o = organisation.data;
  const none = t('common:records.empty');
  const address = [o.street, [o.postalCode, o.city].filter(Boolean).join(' '), o.region]
    .filter((x) => x !== undefined && x !== '')
    .join(', ');
  return (
    <ContactPage
      kind="organisation"
      record={o}
      me={me}
      description={o.domains[0]}
      outreach={o.outreach}
      details={[
        {
          key: 'domains',
          term: t('contacts.page.domains'),
          details:
            o.domains.length === 0
              ? none
              : o.domains.map((d) => (
                  <a
                    key={d}
                    href={`https://${d}`}
                    target="_blank"
                    rel="noopener noreferrer nofollow"
                    className={styles['link']}
                  >
                    {d}{' '}
                  </a>
                )),
        },
        { key: 'address', term: t('contacts.merge.address'), details: address === '' ? none : address },
        {
          key: 'size',
          term: t('contacts.form.size'),
          details: o.size === undefined ? none : labels.size(o.size),
        },
        { key: 'industry', term: t('contacts.form.industry'), details: o.industry ?? none },
      ]}
      links={
        <Links
          kind="organisation"
          recordId={o.id}
          rows={peopleRows(o.id, o.people)}
          total={o.peopleCount}
          readOnly={o.deletedAt !== undefined}
        />
      }
    />
  );
}
