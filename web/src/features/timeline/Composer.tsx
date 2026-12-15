// The composer above a record's timeline (docs/proposals/crm-core.md §3.5, docs/SPEC.md R-5.1.11): a
// Markdown note, or an activity planned (or logged as done), each one command linked to the record.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import type { Me } from '../../api/client';
import { Button, Checkbox, FormField, Textarea } from '../../ui/base';
import { Tab, TabList, TabPanel, Tabs } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { useToast } from '../../ui/overlay';
import { activityFields, dueProblem, newActivity, type ActivityDraft } from './activityDraft';
import { ActivityForm } from './ActivityForm';
import { activityChanges, linksOf, type Subject } from './api';
import { useTimelineErrors } from './labels';
import styles from './Timeline.module.css';

/** The most characters a note has (R-3.7.5). */
export const NOTE_MAX = 100_000;

export function Composer({ subject, me }: { subject: Subject; me: Me }) {
  const { t } = useTranslation('common');
  const [tab, setTab] = useState('note');
  return (
    <section className={styles['composer']} aria-label={t('timeline.composer.label')}>
      <Tabs value={tab} onValueChange={setTab}>
        <TabList label={t('timeline.composer.label')}>
          <Tab value="note">{t('timeline.composer.note')}</Tab>
          <Tab value="activity">{t('timeline.composer.activity')}</Tab>
        </TabList>
        <TabPanel value="note">
          <NoteComposer subject={subject} />
        </TabPanel>
        <TabPanel value="activity">
          <ActivityComposer subject={subject} me={me} />
        </TabPanel>
      </Tabs>
    </section>
  );
}

function NoteComposer({ subject }: { subject: Subject }) {
  const { t } = useTranslation('common');
  const errors = useTimelineErrors();
  const toast = useToast();
  const create = useCommand('/v1/commands/note.create', activityChanges);
  const [body, setBody] = useState('');
  return (
    <form
      className={styles['form']}
      onSubmit={(e) => {
        e.preventDefault();
        if (body.trim() === '') return;
        create.mutate(
          { body: { body, ...linksOf(subject) } },
          {
            onSuccess: () => {
              setBody('');
              toast.success(t('timeline.composer.noteAdded'));
            },
          },
        );
      }}
    >
      <FormField label={t('timeline.composer.noteLabel')} hint={t('timeline.composer.markdownHint')}>
        <Textarea
          required
          rows={4}
          maxLength={NOTE_MAX}
          value={body}
          onChange={(e) => {
            setBody(e.target.value);
          }}
        />
      </FormField>
      {create.error === null ? null : <ErrorMessage error={create.error} messages={errors} />}
      <div className={styles['actions']}>
        <Button type="submit" variant="primary" loading={create.isPending} disabled={body.trim() === ''}>
          {t('timeline.composer.addNote')}
        </Button>
      </div>
    </form>
  );
}

function ActivityComposer({ subject, me }: { subject: Subject; me: Me }) {
  const { t } = useTranslation('common');
  const errors = useTimelineErrors();
  const toast = useToast();
  const create = useCommand('/v1/commands/activity.create', activityChanges);
  const [draft, setDraft] = useState<ActivityDraft>(() => newActivity(me.user.id));
  const [done, setDone] = useState(false);
  const [checked, setChecked] = useState(false);
  return (
    <form
      className={styles['form']}
      onSubmit={(e) => {
        e.preventDefault();
        setChecked(true);
        if (draft.subject.trim() === '' || dueProblem(draft) !== null) return;
        create.mutate(
          { body: { ...activityFields(draft), ...linksOf(subject), ...(done && { done: true }) } },
          {
            onSuccess: () => {
              toast.success(t(done ? 'timeline.composer.activityLogged' : 'timeline.composer.activityAdded'));
              setDraft(newActivity(me.user.id, draft.type));
              setDone(false);
              setChecked(false);
            },
          },
        );
      }}
    >
      <ActivityForm draft={draft} onChange={setDraft} line={subject.line} checked={checked} />
      <Checkbox
        label={t('timeline.composer.alreadyDone')}
        checked={done}
        onCheckedChange={(next) => {
          setDone(next === true);
        }}
      />
      {create.error === null ? null : <ErrorMessage error={create.error} messages={errors} />}
      <div className={styles['actions']}>
        <Button type="submit" variant="primary" loading={create.isPending}>
          {t(done ? 'timeline.composer.logActivity' : 'timeline.composer.addActivity')}
        </Button>
      </div>
    </form>
  );
}
