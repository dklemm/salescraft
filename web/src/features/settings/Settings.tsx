import { Suspense, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import type { Me } from '../../api/client';
import { PageLoading } from '../../app/lazy';
import { Link, useRouter } from '../../app/router';
import { Icon } from '../../ui/base';
import { EmptyState, PageHeader } from '../../ui/data';
import { mayConfigure } from '../../ui/people';
import { AGENTS_PATH } from '../agents/api';
import { OUTREACH_PATH } from '../outreach/api';
import { isCurrent } from '../shell/nav';
import { SIGN_IN_PATH } from './signInForm';
import styles from './Settings.module.css';

/**
 * The settings sections, in order, each a page of its own (docs/SPEC.md R-5.1.8); Integrations',
 * Agents' and Outreach's pages are their features' own (features/integrations, R-5.1.19;
 * features/agents, R-5.1.23; features/outreach, R-5.1.25).
 */
export const SECTIONS = [
  { path: '/settings/lines', label: 'settings.nav.lines' },
  { path: '/settings/pipelines', label: 'settings.nav.pipelines' },
  { path: '/settings/products', label: 'settings.nav.products' },
  { path: '/settings/fields', label: 'settings.nav.fields' },
  { path: '/settings/activity-types', label: 'settings.nav.activityTypes' },
  { path: '/settings/lost-reasons', label: 'settings.nav.lostReasons' },
  { path: '/settings/integrations', label: 'settings.nav.integrations' },
  { path: AGENTS_PATH, label: 'settings.nav.agents' },
  { path: OUTREACH_PATH, label: 'settings.nav.outreach' },
  { path: SIGN_IN_PATH, label: 'settings.nav.signIn' },
] as const;

/**
 * The settings page around one section: its header, the sections as links, and the section. Members
 * are told the settings are for owners and admins (the commands would refuse them anyway), after what
 * the section has for them (`forMembers`: Sign-in's outcome of a link from the user menu).
 */
export function SettingsPage({
  me,
  children,
  forMembers,
}: {
  me: Me;
  children: ReactNode;
  forMembers?: ReactNode;
}) {
  const { t } = useTranslation('shell');
  const { path } = useRouter();
  return (
    <>
      <PageHeader title={t('settings.title')} description={t('settings.description')} />
      {mayConfigure(me) ? (
        <div className={styles['layout']}>
          <nav aria-label={t('settings.nav.label')}>
            <ul className={styles['sections']}>
              {SECTIONS.map((s) => (
                <li key={s.path}>
                  <Link
                    to={s.path}
                    className={styles['sectionLink']}
                    aria-current={isCurrent(s.path, path) ? 'page' : undefined}
                  >
                    {t(s.label)}
                  </Link>
                </li>
              ))}
            </ul>
          </nav>
          <div className={styles['content']}>
            {/* A section's chunk loads on first use: placeholders beside the section list meanwhile. */}
            <Suspense fallback={<PageLoading />}>{children}</Suspense>
          </div>
        </div>
      ) : (
        <>
          <Suspense fallback={null}>{forMembers}</Suspense>
          <EmptyState
            icon={Icon.CircleAlert}
            title={t('settings.forbidden.title')}
            description={t('settings.forbidden.text')}
          />
        </>
      )}
    </>
  );
}
