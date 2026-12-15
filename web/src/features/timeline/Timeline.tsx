// A record's timeline (docs/proposals/crm-core.md §3.5, docs/SPEC.md R-3.7.9, R-5.1.11): the planned
// activities first (by when due, overdue ones marked; ticking one completes it and offers the next),
// the pinned notes, then the history newest first: notes in Markdown, done activities and the events
// as sentences, each with who did it (a member, an agent or the CRM itself).
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import type { Me, Schemas } from '../../api/client';
import { useMembers } from '../../api/queries';
import { formatDateTime } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { Avatar, Badge, Button, Checkbox, FormField, Icon, IconButton, Textarea } from '../../ui/base';
import { EmptyState } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { Confirm, Menu, MenuItem, useToast } from '../../ui/overlay';
import { displayName, mayConfigure } from '../../ui/people';
import {
  activityChanges,
  useTimeline,
  type Activity,
  type Note,
  type Subject,
  type TimelineItem,
} from './api';
import { CompleteDialog } from './CompleteDialog';
import { NOTE_MAX } from './Composer';
import { Changes, Related, useEventSentence } from './events';
import { useTypeName } from '../records/activityTypes';
import { FormDialog } from '../records/dialogs';
import { formatDue, useActorName, useTimelineErrors } from './labels';
import { Markdown } from './Markdown';
import styles from './Timeline.module.css';

type Actor = Schemas['Actor'];

/** Who did something: their initials for a member, a badge saying agent or the CRM itself. */
function Who({ actor, name }: { actor: Pick<Actor, 'kind'>; name: string }) {
  const { t } = useTranslation('common');
  if (actor.kind === 'user') return <Avatar name={name} size="sm" decorative />;
  return (
    <Badge tone={actor.kind === 'agent' ? 'accent' : 'neutral'}>
      {t(actor.kind === 'agent' ? 'timeline.actor.agentBadge' : 'timeline.actor.systemBadge')}
    </Badge>
  );
}

interface TimelineProps {
  subject: Subject;
  me: Me;
  /** The record is deleted: its history shows, nothing in it changes. */
  readOnly?: boolean;
}

export function Timeline({ subject, me, readOnly = false }: TimelineProps) {
  const { t } = useTranslation('common');
  const timeline = useTimeline(subject);
  const [completing, setCompleting] = useState<{ activity: Activity; session: number } | null>(null);
  const [open, setOpen] = useState(false);
  if (timeline.isPending) return <p className={styles['muted']}>{t('loading')}</p>;
  if (timeline.isError) return <ErrorMessage error={timeline.error} />;
  const [first] = timeline.data.pages;
  const planned = first?.planned ?? [];
  const pinned = first?.pinned ?? [];
  const items = timeline.data.pages.flatMap((p) => p.items);
  const complete = (activity: Activity) => {
    setCompleting((c) => ({ activity, session: (c?.session ?? 0) + 1 }));
    setOpen(true);
  };
  return (
    <div className={styles['timeline']}>
      <section aria-labelledby="timeline-planned" className={styles['section']}>
        <h2 id="timeline-planned" className={styles['heading']}>
          {t('timeline.planned')}
        </h2>
        {planned.length === 0 ? (
          <p className={styles['muted']}>{t('timeline.nothingPlanned')}</p>
        ) : (
          <ul className={styles['list']}>
            {planned.map((a) => (
              <li key={a.id}>
                <PlannedActivity activity={a} onComplete={complete} readOnly={readOnly} />
              </li>
            ))}
          </ul>
        )}
        {first?.plannedMore === true ? (
          <p className={styles['muted']}>{t('timeline.plannedCapped', { count: planned.length })}</p>
        ) : null}
      </section>
      {pinned.length === 0 ? null : (
        <section aria-labelledby="timeline-pinned" className={styles['section']}>
          <h2 id="timeline-pinned" className={styles['heading']}>
            {t('timeline.pinned')}
          </h2>
          <ul className={styles['list']}>
            {pinned.map((n) => (
              <li key={n.id}>
                <NoteEntry
                  note={n}
                  actor={{ kind: n.author.kind, ...(n.author.id !== undefined && { id: n.author.id }) }}
                  me={me}
                  readOnly={readOnly}
                />
              </li>
            ))}
          </ul>
          {first?.pinnedMore === true ? (
            <p className={styles['muted']}>{t('timeline.pinnedCapped', { count: pinned.length })}</p>
          ) : null}
        </section>
      )}
      <section aria-labelledby="timeline-history" className={styles['section']}>
        <h2 id="timeline-history" className={styles['heading']}>
          {t('timeline.history')}
        </h2>
        {items.length === 0 ? (
          <EmptyState
            headingLevel={3}
            title={t('timeline.emptyTitle')}
            description={t('timeline.emptyText')}
          />
        ) : (
          <ol className={styles['list']}>
            {items.map((item) => (
              <li key={itemKey(item)}>
                <HistoryEntry item={item} subject={subject} me={me} readOnly={readOnly} />
              </li>
            ))}
          </ol>
        )}
        {timeline.hasNextPage ? (
          <Button
            loading={timeline.isFetchingNextPage}
            onClick={() => {
              void timeline.fetchNextPage();
            }}
          >
            {t('timeline.older')}
          </Button>
        ) : null}
      </section>
      {completing === null ? null : (
        <CompleteDialog
          key={completing.session}
          activity={completing.activity}
          me={me}
          open={open}
          onOpenChange={setOpen}
        />
      )}
    </div>
  );
}

function itemKey(item: TimelineItem): string {
  return `${item.kind}-${item.note?.id ?? item.activity?.id ?? item.event?.id ?? item.at}`;
}

/** An open activity: ticking it opens "Schedule the next one?". */
function PlannedActivity({
  activity,
  onComplete,
  readOnly,
}: {
  activity: Activity;
  onComplete: (a: Activity) => void;
  readOnly: boolean;
}) {
  const { t } = useTranslation('common');
  const { locale } = useLocale();
  const typeName = useTypeName();
  const members = useMembers();
  const assignee = members.data?.find((m) => m.userId === activity.assigneeId);
  return (
    <article className={styles['entry']} aria-label={activity.subject}>
      <Checkbox
        label={t('timeline.activity.markDone', { subject: activity.subject })}
        className={styles['srLabel']}
        checked={false}
        disabled={readOnly}
        onCheckedChange={(checked) => {
          if (checked === true) onComplete(activity);
        }}
      />
      <div className={styles['body']}>
        <p className={styles['title']}>{activity.subject}</p>
        <p className={styles['meta']}>
          {typeName(activity.type)} · {formatDue(locale, activity)}
          {activity.due === 'overdue' ? (
            <>
              {' '}
              <Badge tone="danger">{t('timeline.due.overdue')}</Badge>
            </>
          ) : activity.due === 'today' ? (
            <>
              {' '}
              <Badge tone="warning">{t('timeline.due.today')}</Badge>
            </>
          ) : null}
          {assignee === undefined ? null : <> · {displayName(assignee)}</>}
        </p>
        {activity.body === '' ? null : <p className={styles['text']}>{activity.body}</p>}
      </div>
    </article>
  );
}

function HistoryEntry({
  item,
  subject,
  me,
  readOnly,
}: {
  item: TimelineItem;
  subject: Subject;
  me: Me;
  readOnly: boolean;
}) {
  if (item.note !== undefined)
    return <NoteEntry note={item.note} actor={item.actor} me={me} readOnly={readOnly} />;
  if (item.activity !== undefined)
    return <DoneActivity activity={item.activity} actor={item.actor} at={item.at} readOnly={readOnly} />;
  if (item.event !== undefined)
    return <EventEntry event={item.event} actor={item.actor} at={item.at} subject={subject} />;
  return null;
}

/** A done activity; unticking it opens it again (activity.reopen). */
function DoneActivity({
  activity,
  actor,
  at,
  readOnly,
}: {
  activity: Activity;
  actor: Actor;
  at: string;
  readOnly: boolean;
}) {
  const { t } = useTranslation('common');
  const { locale } = useLocale();
  const typeName = useTypeName();
  const actorName = useActorName();
  const errors = useTimelineErrors();
  const reopen = useCommand('/v1/commands/activity.reopen', activityChanges);
  const name = actorName(actor);
  return (
    <article className={styles['entry']} aria-label={activity.subject}>
      <Checkbox
        label={t('timeline.activity.markOpen', { subject: activity.subject })}
        className={styles['srLabel']}
        checked
        disabled={readOnly || reopen.isPending}
        onCheckedChange={(checked) => {
          if (checked === false)
            reopen.mutate({ body: { activityId: activity.id }, version: activity.version });
        }}
      />
      <div className={styles['body']}>
        <p className={styles['title']}>{activity.subject}</p>
        <p className={styles['meta']}>
          <Who actor={actor} name={name} />{' '}
          {t('timeline.activity.doneBy', { actor: name, type: typeName(activity.type) })} ·{' '}
          <time dateTime={at}>{formatDateTime(locale, at)}</time>
        </p>
        {activity.body === '' ? null : <p className={styles['text']}>{activity.body}</p>}
        {reopen.error === null ? null : <ErrorMessage error={reopen.error} messages={errors} />}
      </div>
    </article>
  );
}

/** An event as a sentence, what it changed, and the other records it named. */
function EventEntry({
  event,
  actor,
  at,
  subject,
}: {
  event: Schemas['Event'];
  actor: Actor;
  at: string;
  subject: Subject;
}) {
  const { locale } = useLocale();
  const actorName = useActorName();
  const sentence = useEventSentence(subject);
  const name = actorName(actor);
  return (
    <article className={styles['entry']}>
      <Who actor={actor} name={name} />
      <div className={styles['body']}>
        <p className={styles['sentence']}>
          {sentence(event, name)} <Related event={event} subject={subject} />
        </p>
        <Changes changes={event.changes} entities={event.entities} />
        <p className={styles['meta']}>
          <time dateTime={at}>{formatDateTime(locale, at)}</time>
        </p>
      </div>
    </article>
  );
}

/**
 * A note: its author, when, its Markdown, and its menu: pin or unpin; edit for its author; delete for
 * its author, owners and admins (R-3.7.5; the server decides).
 */
function NoteEntry({
  note,
  actor,
  me,
  readOnly,
}: {
  note: Note;
  actor: Pick<Actor, 'kind'> & { id?: string; name?: string };
  me: Me;
  readOnly: boolean;
}) {
  const { t } = useTranslation('common');
  const { locale } = useLocale();
  const toast = useToast();
  const errors = useTimelineErrors();
  const actorName = useActorName();
  const pin = useCommand('/v1/commands/note.pin', activityChanges);
  const remove = useCommand('/v1/commands/note.delete', activityChanges);
  const [editing, setEditing] = useState(0);
  const [editOpen, setEditOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const name = actorName(actor);
  const mine = note.author.kind === 'user' && note.author.id === me.user.id;
  return (
    <article className={styles['entry']}>
      <Who actor={actor} name={name} />
      <div className={styles['body']}>
        <div className={styles['noteHead']}>
          <p className={styles['meta']}>
            {t('timeline.note.by', { actor: name })} ·{' '}
            <time dateTime={note.createdAt}>{formatDateTime(locale, note.createdAt)}</time>
            {note.editedAt === undefined ? null : <> · {t('timeline.note.edited')}</>}
            {note.pinned ? (
              <>
                {' '}
                <Badge tone="accent">{t('timeline.note.pinnedBadge')}</Badge>
              </>
            ) : null}
          </p>
          {readOnly ? null : (
            <Menu
              align="end"
              trigger={
                <IconButton
                  size="sm"
                  variant="ghost"
                  label={t('timeline.note.actions')}
                  icon={<Icon.Ellipsis size={16} />}
                />
              }
            >
              <MenuItem
                onSelect={() => {
                  pin.mutate({ body: { noteId: note.id, pinned: !note.pinned }, version: note.version });
                }}
              >
                {t(note.pinned ? 'timeline.note.unpin' : 'timeline.note.pin')}
              </MenuItem>
              {mine ? (
                <MenuItem
                  onSelect={() => {
                    setEditing((n) => n + 1);
                    setEditOpen(true);
                  }}
                >
                  {t('timeline.note.edit')}
                </MenuItem>
              ) : null}
              {mine || mayConfigure(me) ? (
                <MenuItem
                  onSelect={() => {
                    setDeleting(true);
                  }}
                >
                  {t('timeline.note.delete')}
                </MenuItem>
              ) : null}
            </Menu>
          )}
        </div>
        <Markdown text={note.body} />
        {pin.error === null ? null : <ErrorMessage error={pin.error} messages={errors} />}
      </div>
      {editing === 0 ? null : (
        <EditNote key={editing} note={note} open={editOpen} onOpenChange={setEditOpen} />
      )}
      <Confirm
        open={deleting}
        onOpenChange={(next) => {
          setDeleting(next);
          if (!next) remove.reset();
        }}
        title={t('timeline.note.deleteTitle')}
        description={t('timeline.note.deleteText')}
        confirmLabel={t('timeline.note.delete')}
        onConfirm={() =>
          remove.mutateAsync({ body: { noteId: note.id }, version: note.version }).then(() => {
            toast.success(t('timeline.note.deleted'));
          })
        }
      >
        {remove.error === null ? null : <ErrorMessage error={remove.error} messages={errors} />}
      </Confirm>
    </article>
  );
}

function EditNote({
  note,
  open,
  onOpenChange,
}: {
  note: Note;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('common');
  const errors = useTimelineErrors();
  const update = useCommand('/v1/commands/note.update', activityChanges);
  const [body, setBody] = useState(note.body);
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      size="lg"
      title={t('timeline.note.editTitle')}
      submitLabel={t('save')}
      busy={update.isPending}
      error={update.error}
      errors={errors}
      onSubmit={() => {
        if (body.trim() === '' || body === note.body) {
          onOpenChange(false);
          return;
        }
        update.mutate(
          { body: { noteId: note.id, body }, version: note.version },
          {
            onSuccess: () => {
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <FormField label={t('timeline.composer.noteLabel')} hint={t('timeline.composer.markdownHint')}>
        <Textarea
          required
          rows={6}
          maxLength={NOTE_MAX}
          value={body}
          onChange={(e) => {
            setBody(e.target.value);
          }}
        />
      </FormField>
    </FormDialog>
  );
}
