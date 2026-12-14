import { useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import type { Me } from '../../api/client';
import { Link, useRouter } from '../../app/router';
import { LineSwitcher } from './LineSwitcher';
import { ALL_LINES, SelectedLineContext } from './selectedLine';
import { UserMenu } from './UserMenu';
import { displayName } from '../../ui/people';

/** The workspace shell: the top bar (workspace, business-line switcher, navigation, user menu). */
export function Shell({ me, children }: { me: Me; children: ReactNode }) {
  const { t } = useTranslation('shell');
  const { path } = useRouter();
  const [line, select] = useState(ALL_LINES);
  const selected = useMemo(() => ({ line, select }), [line]);
  const nav = [
    { to: '/', label: t('nav.home') },
    { to: '/members', label: t('nav.members') },
  ];
  return (
    <SelectedLineContext value={selected}>
      <header className="topbar">
        <span className="workspace">{me.workspace.name}</span>
        <LineSwitcher />
        <nav aria-label={t('nav.label')}>
          {nav.map((n) => (
            <Link key={n.to} to={n.to} aria-current={path === n.to ? 'page' : undefined}>
              {n.label}
            </Link>
          ))}
        </nav>
        <span className="spacer" />
        <UserMenu me={me} />
      </header>
      <main className="page">{children}</main>
    </SelectedLineContext>
  );
}

/** The workspace's home: empty until the CRM's own views arrive. */
export function Home({ me }: { me: Me }) {
  const { t } = useTranslation('shell');
  return (
    <>
      <h1>{t('home.title', { name: displayName(me.user) })}</h1>
      <p>{t('home.empty')}</p>
    </>
  );
}

/** A path the app does not have. */
export function NotFound() {
  const { t } = useTranslation('shell');
  return (
    <>
      <h1>{t('notFound.title')}</h1>
      <p>
        <Link to="/">{t('notFound.home')}</Link>
      </p>
    </>
  );
}
