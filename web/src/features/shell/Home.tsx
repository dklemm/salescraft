import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import type { Me } from '../../api/client';
import { useInvites, useMembers } from '../../api/queries';
import { Link } from '../../app/router';
import { Badge, Button, buttonClass, Card, Icon } from '../../ui/base';
import { PALETTE_CHORD, ShortcutKeys, useCommandCenter } from '../../ui/command';
import { PageHeader } from '../../ui/data';
import { displayName } from '../../ui/people';
import { SearchGlyph } from './glyphs';
import styles from './Home.module.css';

/**
 * The workspace's home until the CRM's own views come (R-5.1.2; Today replaces it with crm-core):
 * getting started, a short list of first steps.
 */
export function Home({ me }: { me: Me }) {
  const { t } = useTranslation('shell');
  const admin = me.role === 'owner' || me.role === 'admin';
  return (
    <>
      <PageHeader
        title={t('home.title', { name: displayName(me.user) })}
        description={t('home.description', { workspace: me.workspace.name })}
      />
      <Card className={styles['steps']}>
        <h2 className={styles['heading']}>{t('home.gettingStarted')}</h2>
        <ol className={styles['list']}>
          {admin ? <InviteStep /> : null}
          <PaletteStep />
        </ol>
      </Card>
    </>
  );
}

interface StepProps {
  title: string;
  text: ReactNode;
  done?: boolean;
  action?: ReactNode;
}

function Step({ title, text, done = false, action }: StepProps) {
  const { t } = useTranslation('shell');
  return (
    <li className={styles['step']}>
      <span className={done ? styles['markDone'] : styles['mark']} aria-hidden="true">
        {done ? <Icon.Check size={14} /> : null}
      </span>
      <div className={styles['text']}>
        <h3 className={styles['title']}>
          {title}
          {done ? <Badge tone="success">{t('home.done')}</Badge> : null}
        </h3>
        <p className={styles['sentence']}>{text}</p>
      </div>
      {action === undefined ? null : <div className={styles['action']}>{action}</div>}
    </li>
  );
}

/**
 * Done once the team is more than the reader: another member, or an invitation that can still be
 * accepted. An expired one does not count, since nobody can join with it (R-5.1.2;
 * docs/assumptions/design-system.md, assumed 2026-12-15).
 */
function InviteStep() {
  const { t } = useTranslation('shell');
  const members = useMembers();
  const invites = useInvites();
  // The page's own clock, read once when it opens: render stays pure.
  const [now] = useState(Date.now);
  const done =
    (members.data?.length ?? 0) > 1 ||
    (invites.data ?? []).some((invite) => Date.parse(invite.expiresAt) > now);
  return (
    <Step
      title={t('home.invite.title')}
      text={done ? t('home.invite.done') : t('home.invite.text')}
      done={done}
      action={
        <Link to="/members" className={buttonClass({ variant: done ? 'secondary' : 'primary' })}>
          {done ? t('home.invite.more') : t('home.invite.action')}
        </Link>
      }
    />
  );
}

/** A hint at the palette, with its keys. */
function PaletteStep() {
  const { t } = useTranslation('shell');
  const { openPalette, openShortcuts, apple } = useCommandCenter();
  return (
    <Step
      title={t('home.palette.title')}
      text={
        <>
          {t('home.palette.text')} <ShortcutKeys keys={[PALETTE_CHORD]} apple={apple} />
        </>
      }
      action={
        <>
          <Button variant="ghost" onClick={openShortcuts}>
            {t('home.palette.shortcuts')}
          </Button>
          <Button icon={<SearchGlyph />} onClick={openPalette}>
            {t('home.palette.action')}
          </Button>
        </>
      }
    />
  );
}
