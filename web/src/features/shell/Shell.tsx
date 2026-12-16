import { useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import type { Me } from '../../api/client';
import { useBusinessLines } from '../../api/queries';
import { Link, useRouter } from '../../app/router';
import { formatInteger } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { IconButton, Button } from '../../ui/base';
import a11y from '../../ui/base/a11y.module.css';
import { CommandProvider, PALETTE_CHORD, ShortcutKeys, useCommandCenter } from '../../ui/command';
import { Drawer, ToastProvider } from '../../ui/overlay';
import { APPROVALS_PATH, PENDING_READ, usePendingProposals } from '../approvals/api';
import { countsOf, useLeadCounts } from '../leads/api';
import { QuickAddProvider } from '../search/QuickAdd';
import { SearchPalette } from '../search/SearchPalette';
import { AccountFailure, AccountProvider } from './account';
import { MenuGlyph, SearchGlyph } from './glyphs';
import { LineSwitcher } from './LineSwitcher';
import { hasRoute } from '../../app/routes';
import { isCurrent, visibleNav } from './nav';
import { ALL_LINES, SelectedLineContext, useSelectedLine } from './selectedLine';
import styles from './Shell.module.css';
import { ShellCommands } from './ShellCommands';
import { UserMenu } from './UserMenu';

interface ShellProps {
  me: Me;
  children: ReactNode;
  /** ⌘ (Apple) or Ctrl for the palette; found from the browser when left out. */
  apple?: boolean | undefined;
}

/**
 * The workspace shell (R-5.1.2): a left sidebar (the workspace, the business-line switcher, search,
 * the pages, the user menu), which at phone width is a drawer opened from a slim top bar; the page
 * beside it; the toasts, the command palette with its search results and quick add, and the shortcuts
 * around both.
 */
export function Shell({ me, children, apple }: ShellProps) {
  const { t } = useTranslation('shell');
  const [chosen, select] = useState(ALL_LINES);
  const lines = useBusinessLines();
  // A line the person can no longer pick (archived, or their access to it removed) scopes nothing:
  // the switcher and every page below it read "all" (R-5.1.2: the views are scoped to what the
  // switcher shows). The choice itself is reset too, so the line coming back to the list later does
  // not re-scope the views to a line the person last saw replaced by "all".
  const gone = chosen !== ALL_LINES && lines.data !== undefined && !lines.data.some((l) => l.id === chosen);
  if (gone) select(ALL_LINES);
  const line = gone ? ALL_LINES : chosen;
  const selected = useMemo(() => ({ line, select }), [line]);
  return (
    <SelectedLineContext value={selected}>
      <ToastProvider>
        <CommandProvider apple={apple}>
          <AccountProvider>
            <ShellCommands me={me} />
            <SearchPalette />
            <QuickAddProvider me={me}>
              <div className={styles['shell']}>
                <PhoneBar me={me} />
                <aside className={styles['sidebar']} aria-label={t('sidebar.label')}>
                  <p className={styles['workspace']}>{me.workspace.name}</p>
                  <SidebarBody me={me} />
                </aside>
                <main className={styles['main']}>
                  <AccountFailure />
                  {children}
                </main>
              </div>
            </QuickAddProvider>
          </AccountProvider>
        </CommandProvider>
      </ToastProvider>
    </SelectedLineContext>
  );
}

/** Below 48 rem: the workspace's name and a button that opens the sidebar as a drawer. */
function PhoneBar({ me }: { me: Me }) {
  const { t } = useTranslation('shell');
  const [open, setOpen] = useState(false);
  const close = () => {
    setOpen(false);
  };
  return (
    <header className={styles['topbar']}>
      <Drawer
        side="left"
        open={open}
        onOpenChange={setOpen}
        trigger={<IconButton label={t('sidebar.open')} icon={<MenuGlyph />} />}
        title={me.workspace.name}
      >
        <SidebarBody me={me} onLeave={close} />
      </Drawer>
      <span className={styles['workspace']}>{me.workspace.name}</span>
    </header>
  );
}

/**
 * What the sidebar holds below the workspace's name. In the drawer, `onLeave` closes it when a page
 * is chosen or the palette opened.
 */
function SidebarBody({ me, onLeave }: { me: Me; onLeave?: () => void }) {
  const { t } = useTranslation('shell');
  const { path } = useRouter();
  const { openPalette, apple } = useCommandCenter();
  return (
    <div className={styles['body']}>
      <LineSwitcher />
      <Button
        variant="secondary"
        fullWidth
        className={styles['search']}
        icon={<SearchGlyph />}
        aria-keyshortcuts={apple ? 'Meta+K' : 'Control+K'}
        onClick={() => {
          onLeave?.();
          openPalette();
        }}
      >
        <span className={styles['searchText']}>{t('search')}</span>
        <ShortcutKeys keys={[PALETTE_CHORD]} apple={apple} />
      </Button>
      <nav aria-label={t('nav.label')}>
        <ul className={styles['nav']}>
          {visibleNav(me.role, hasRoute).map((page) => {
            const Glyph = page.icon;
            return (
              <li key={page.to}>
                <Link
                  to={page.to}
                  className={styles['navLink']}
                  aria-current={isCurrent(page.to, path) ? 'page' : undefined}
                  onClick={onLeave}
                >
                  <Glyph size={16} />
                  {t(page.label)}
                  {page.to === LEADS ? <NewLeadsBadge /> : null}
                  {page.to === APPROVALS_PATH ? <PendingBadge /> : null}
                </Link>
              </li>
            );
          })}
        </ul>
      </nav>
      <div className={styles['foot']}>
        <UserMenu me={me} />
      </div>
    </div>
  );
}

const LEADS = '/leads';

/**
 * The new leads in the line the switcher shows (every line under "All lines"), beside Leads in the
 * navigation (docs/proposals/inbound.md §3 "Web", R-5.1.2); nothing while there are none or the counts
 * cannot be read. Screen readers hear "Leads, 3 new".
 */
function NewLeadsBadge() {
  const { t } = useTranslation('shell');
  const { locale } = useLocale();
  const { line } = useSelectedLine();
  const counts = useLeadCounts();
  const fresh = counts.data === undefined ? 0 : countsOf(counts.data, line).new;
  if (fresh === 0) return null;
  return (
    <>
      <span className={styles['count']} aria-hidden="true">
        {formatInteger(locale, fresh)}
      </span>
      <span className={a11y['visuallyHidden']}>{t('nav.newLeads', { count: fresh })}</span>
    </>
  );
}

/**
 * The proposals waiting for a decision that the reader may decide, beside Approvals in the navigation
 * (docs/proposals/agents.md §3.8, R-5.1.2), whatever line the switcher shows: "99+" past what is read;
 * nothing while there are none or they cannot be read. Screen readers hear "Approvals, 3 waiting".
 */
function PendingBadge() {
  const { t } = useTranslation('shell');
  const { locale } = useLocale();
  const pending = usePendingProposals();
  const count = pending.data?.proposals.length ?? 0;
  if (count === 0) return null;
  const many = pending.data?.more === true || count >= PENDING_READ;
  const shown = many
    ? t('nav.manyPending', { count: formatInteger(locale, PENDING_READ - 1) })
    : formatInteger(locale, count);
  return (
    <>
      <span className={styles['count']} aria-hidden="true">
        {shown}
      </span>
      <span className={a11y['visuallyHidden']}>{t('nav.pendingProposals', { count, shown })}</span>
    </>
  );
}
