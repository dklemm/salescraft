// Today, the home page (`/`; docs/proposals/crm-core.md §3.5, docs/SPEC.md R-5.1.15): a welcome, then for
// a workspace still being set up the first-run checklist (a business line with its pipeline, a person, a
// deal; inviting the team; the palette), then the reader's day for the line the switcher shows: their
// overdue activities, those due today, their open deals without a next activity and their rotting
// deals. An activity is checked off in place: ticking it opens "Schedule the next one?".
import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { usePipelines } from '../../api/catalogue';
import type { Me } from '../../api/client';
import { useInvites, useMembers } from '../../api/queries';
import { Link } from '../../app/router';
import { Badge, Button, buttonClass, Card, Icon } from '../../ui/base';
import { PALETTE_CHORD, ShortcutKeys, useCommandCenter } from '../../ui/command';
import { PageHeader } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { displayName, mayConfigure } from '../../ui/people';
import { contactPath } from '../contacts/api';
import { dealPath, type Deal } from '../deals/api';
import { DealFlags } from '../deals/DealCard';
import { MoneyValue } from '../records/CustomFieldValue';
import { useQuickAdd } from '../search/QuickAdd';
import { ALL_LINES, useSelectedLine } from '../shell/selectedLine';
import { SearchGlyph } from '../shell/glyphs';
import type { Activity } from '../timeline/api';
import { CompleteDialog } from '../timeline/CompleteDialog';
import { MarkDone, OpenActivityMeta } from '../timeline/OpenActivity';
import { useAnyDeal, useAnyPerson, useToday } from './api';
import styles from './Today.module.css';

export function Today({ me }: { me: Me }) {
  const { t } = useTranslation('today');
  const { line } = useSelectedLine();
  const day = useToday(line === ALL_LINES ? undefined : line);
  const quickAdd = useQuickAdd();
  const [completing, setCompleting] = useState<{ activity: Activity; session: number } | null>(null);
  const [open, setOpen] = useState(false);
  const complete = (activity: Activity) => {
    setCompleting((c) => ({ activity, session: (c?.session ?? 0) + 1 }));
    setOpen(true);
  };
  const data = day.data;
  return (
    <>
      <PageHeader
        title={t('title', { name: displayName(me.user) })}
        description={t('description', { workspace: me.workspace.name })}
        actions={
          <Button
            variant="primary"
            onClick={() => {
              quickAdd('activity');
            }}
          >
            {t('newActivity')}
          </Button>
        }
      />
      <FirstRun me={me} />
      {/* A day that failed to load shows only why: its lists are not "loading" any more (R-5.1.15). */}
      {day.isError ? (
        <ErrorMessage error={day.error} />
      ) : (
        <div className={styles['day']}>
          <Section
            id="today-overdue"
            title={t('overdue.title')}
            count={data?.overdue.length}
            empty={t('overdue.empty')}
          >
            {data?.overdue.map((a) => (
              <ActivityRow key={a.id} activity={a} onComplete={complete} />
            ))}
          </Section>
          <Section id="today-due" title={t('due.title')} count={data?.today.length} empty={t('due.empty')}>
            {data?.today.map((a) => (
              <ActivityRow key={a.id} activity={a} onComplete={complete} />
            ))}
          </Section>
          <Section
            id="today-no-next"
            title={t('noNext.title')}
            count={data?.dealsWithoutNextActivity.length}
            empty={t('noNext.empty')}
          >
            {data?.dealsWithoutNextActivity.map((d) => (
              <DealRow key={d.id} deal={d} />
            ))}
          </Section>
          <Section
            id="today-rotting"
            title={t('rotting.title')}
            count={data?.rottingDeals.length}
            empty={t('rotting.empty')}
          >
            {data?.rottingDeals.map((d) => (
              <DealRow key={d.id} deal={d} />
            ))}
          </Section>
        </div>
      )}
      {completing === null ? null : (
        <CompleteDialog
          key={completing.session}
          activity={completing.activity}
          me={me}
          open={open}
          onOpenChange={setOpen}
        />
      )}
    </>
  );
}

/** One list of the day: its heading with how many, the rows, or a sentence when there are none. */
function Section({
  id,
  title,
  count,
  empty,
  children,
}: {
  id: string;
  title: string;
  /** Undefined while the day loads. */
  count: number | undefined;
  empty: string;
  children: ReactNode;
}) {
  const { t } = useTranslation('common');
  return (
    <Card className={styles['section']}>
      <section aria-labelledby={id}>
        <h2 id={id} className={styles['heading']}>
          {title}
          {count === undefined || count === 0 ? null : <Badge tone="neutral">{count}</Badge>}
        </h2>
        {count === undefined ? (
          <p className={styles['muted']}>{t('loading')}</p>
        ) : count === 0 ? (
          <p className={styles['muted']}>{empty}</p>
        ) : (
          <ul className={styles['rows']}>{children}</ul>
        )}
      </section>
    </Card>
  );
}

/** Where an activity is about: its deal, else its person, else its organisation. */
function recordPath(a: Activity): string | undefined {
  if (a.dealId !== undefined) return dealPath(a.dealId);
  if (a.personId !== undefined) return contactPath('person', a.personId);
  if (a.organisationId !== undefined) return contactPath('organisation', a.organisationId);
  return undefined;
}

/** An open activity: ticking it opens "Schedule the next one?"; its subject leads to its record. */
function ActivityRow({ activity, onComplete }: { activity: Activity; onComplete: (a: Activity) => void }) {
  const to = recordPath(activity);
  return (
    <li className={styles['row']}>
      <MarkDone activity={activity} onComplete={onComplete} className={styles['srLabel']} />
      <div className={styles['body']}>
        <p className={styles['title']}>
          {to === undefined ? (
            activity.subject
          ) : (
            <Link to={to} className={styles['link']}>
              {activity.subject}
            </Link>
          )}
        </p>
        <OpenActivityMeta activity={activity} className={styles['meta']} />
      </div>
    </li>
  );
}

/** An open deal: its title leading to it, its organisation, value and flags. */
function DealRow({ deal }: { deal: Deal }) {
  return (
    <li className={styles['row']}>
      <div className={styles['body']}>
        <p className={styles['title']}>
          <Link to={dealPath(deal.id)} className={styles['link']}>
            {deal.title}
          </Link>
        </p>
        <p className={styles['meta']}>
          {deal.organisationName === undefined ? null : <>{deal.organisationName} · </>}
          <MoneyValue amountMinor={deal.valueMinor} currency={deal.currency} />
        </p>
        <DealFlags deal={deal} />
      </div>
    </li>
  );
}

/**
 * The first-run checklist (docs/proposals/crm-core.md §3.5 "First run leads somewhere"): shown until
 * the reader can see a pipeline, a person and a deal; each step with the button that does it.
 */
function FirstRun({ me }: { me: Me }) {
  const { t } = useTranslation('today');
  const admin = mayConfigure(me);
  const quickAdd = useQuickAdd();
  const pipelines = usePipelines();
  const person = useAnyPerson();
  const deal = useAnyDeal();
  if (pipelines.data === undefined || person.data === undefined || deal.data === undefined) return null;
  const hasPipeline = pipelines.data.length > 0;
  if (hasPipeline && person.data && deal.data) return null;
  return (
    <Card className={styles['steps']}>
      <h2 className={styles['heading']}>{t('firstRun.title')}</h2>
      <ol className={styles['list']}>
        <Step
          title={t('firstRun.line.title')}
          text={
            hasPipeline
              ? t('firstRun.line.done')
              : admin
                ? t('firstRun.line.text')
                : t('firstRun.line.member')
          }
          done={hasPipeline}
          action={
            admin && !hasPipeline ? (
              <Link to="/settings/lines" className={buttonClass({ variant: 'primary' })}>
                {t('firstRun.line.action')}
              </Link>
            ) : undefined
          }
        />
        <Step
          title={t('firstRun.person.title')}
          text={person.data ? t('firstRun.person.done') : t('firstRun.person.text')}
          done={person.data}
          action={
            person.data ? undefined : (
              <Button
                variant="primary"
                onClick={() => {
                  quickAdd('person');
                }}
              >
                {t('firstRun.person.action')}
              </Button>
            )
          }
        />
        <Step
          title={t('firstRun.deal.title')}
          text={
            deal.data
              ? t('firstRun.deal.done')
              : hasPipeline
                ? t('firstRun.deal.text')
                : t('firstRun.deal.needsPipeline')
          }
          done={deal.data}
          action={
            deal.data ? undefined : (
              <Button
                variant={hasPipeline ? 'primary' : 'secondary'}
                disabled={!hasPipeline}
                onClick={() => {
                  quickAdd('deal');
                }}
              >
                {t('firstRun.deal.action')}
              </Button>
            )
          }
        />
        {admin ? <InviteStep /> : null}
        <PaletteStep />
      </ol>
    </Card>
  );
}

interface StepProps {
  title: string;
  text: ReactNode;
  done?: boolean;
  action?: ReactNode;
}

function Step({ title, text, done = false, action }: StepProps) {
  const { t } = useTranslation('today');
  return (
    <li className={styles['step']}>
      <span className={done ? styles['markDone'] : styles['mark']} aria-hidden="true">
        {done ? <Icon.Check size={14} /> : null}
      </span>
      <div className={styles['text']}>
        <h3 className={styles['stepTitle']}>
          {title}
          {done ? <Badge tone="success">{t('firstRun.done')}</Badge> : null}
        </h3>
        <p className={styles['sentence']}>{text}</p>
      </div>
      {action === undefined ? null : <div className={styles['action']}>{action}</div>}
    </li>
  );
}

/**
 * Done once the team is more than the reader: another member, or an invitation that can still be
 * accepted. An expired one does not count, since nobody can join with it (R-5.1.15;
 * docs/assumptions/design-system.md#a52).
 */
function InviteStep() {
  const { t } = useTranslation('today');
  const members = useMembers();
  const invites = useInvites();
  // The page's own clock, read once when it opens: render stays pure.
  const [now] = useState(Date.now);
  const done =
    (members.data?.length ?? 0) > 1 ||
    (invites.data ?? []).some((invite) => Date.parse(invite.expiresAt) > now);
  return (
    <Step
      title={t('firstRun.invite.title')}
      text={done ? t('firstRun.invite.done') : t('firstRun.invite.text')}
      done={done}
      action={
        <Link to="/members" className={buttonClass({ variant: done ? 'secondary' : 'primary' })}>
          {done ? t('firstRun.invite.more') : t('firstRun.invite.action')}
        </Link>
      }
    />
  );
}

/** A hint at the palette, with its keys. */
function PaletteStep() {
  const { t } = useTranslation('today');
  const { openPalette, openShortcuts, apple } = useCommandCenter();
  return (
    <Step
      title={t('firstRun.palette.title')}
      text={
        <>
          {t('firstRun.palette.text')} <ShortcutKeys keys={[PALETTE_CHORD]} apple={apple} />
        </>
      }
      action={
        <>
          <Button variant="ghost" onClick={openShortcuts}>
            {t('firstRun.palette.shortcuts')}
          </Button>
          <Button icon={<SearchGlyph />} onClick={openPalette}>
            {t('firstRun.palette.action')}
          </Button>
        </>
      }
    />
  );
}
