import { useTranslation } from 'react-i18next';

import { Link } from '../../app/router';
import { buttonClass, Icon } from '../../ui/base';
import { EmptyState } from '../../ui/data';

/** A path the app does not have: says so, with the way home. */
export function NotFound() {
  const { t } = useTranslation('shell');
  return (
    <EmptyState
      icon={Icon.CircleAlert}
      title={t('notFound.title')}
      description={t('notFound.text')}
      action={
        <Link to="/" className={buttonClass({ variant: 'primary' })}>
          {t('notFound.home')}
        </Link>
      }
    />
  );
}
