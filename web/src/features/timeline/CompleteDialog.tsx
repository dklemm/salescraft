// Completing an activity asks "Schedule the next one?" (docs/proposals/crm-core.md §3.5, docs/SPEC.md
// R-3.7.4): the next activity starts with the completed one's type and assignee (the completed one's
// assignee only while they may still be assigned to its line, else the reader, as the server falls back;
// docs/assumptions/crm-core.md#a90); "Complete" alone or
// "Complete and schedule" sends one activity.complete with the version read (If-Match), the next one
// created in the same command.
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import type { Me } from '../../api/client';
import { useMembers } from '../../api/queries';
import { Button } from '../../ui/base';
import { ErrorMessage } from '../../ui/messages';
import { Dialog, useToast } from '../../ui/overlay';
import { mayOwn } from '../records/OwnerPicker';
import { activityFields, dueProblem, newActivity, type ActivityDraft } from './activityDraft';
import { ActivityForm } from './ActivityForm';
import { activityChanges, type Activity } from './api';
import { useTimelineErrors } from './labels';
import styles from './Timeline.module.css';

interface CompleteDialogProps {
  activity: Activity;
  me: Me;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function CompleteDialog({ activity, me, open, onOpenChange }: CompleteDialogProps) {
  const { t } = useTranslation('common');
  const errors = useTimelineErrors();
  const toast = useToast();
  const formId = useId();
  const complete = useCommand('/v1/commands/activity.complete', activityChanges);
  const members = useMembers();
  const [draft, setDraft] = useState<ActivityDraft>(() =>
    newActivity(activity.assigneeId ?? me.user.id, activity.type),
  );
  const [assigneeChosen, setAssigneeChosen] = useState(false);
  const [checked, setChecked] = useState(false);
  // Until the reader picks someone, the assignee is the completed one's while they may still be
  // assigned to its line, else the reader; while the members load it is left to the server, which
  // decides the same.
  const inherited = activity.assigneeId;
  const kept = members.data?.find((m) => m.userId === inherited);
  const prefilled =
    inherited === undefined
      ? me.user.id
      : members.data === undefined
        ? null
        : kept !== undefined && mayOwn(kept, activity.businessLineId)
          ? inherited
          : me.user.id;
  const shown: ActivityDraft = assigneeChosen ? draft : { ...draft, assigneeId: prefilled };
  const send = (schedule: boolean) => {
    if (schedule) {
      setChecked(true);
      if (shown.subject.trim() === '' || dueProblem(shown) !== null) return;
    }
    complete.mutate(
      {
        body: { activityId: activity.id, ...(schedule && { next: activityFields(shown) }) },
        version: activity.version,
      },
      {
        onSuccess: () => {
          toast.success(t(schedule ? 'timeline.complete.doneAndNext' : 'timeline.complete.done'));
          onOpenChange(false);
        },
      },
    );
  };
  return (
    <Dialog
      open={open}
      size="lg"
      onOpenChange={(next) => {
        if (!complete.isPending) onOpenChange(next);
      }}
      title={t('timeline.complete.title')}
      description={t('timeline.complete.description', { subject: activity.subject })}
      footer={
        <>
          <Button
            disabled={complete.isPending}
            onClick={() => {
              send(false);
            }}
          >
            {t('timeline.complete.only')}
          </Button>
          <Button type="submit" form={formId} variant="primary" loading={complete.isPending}>
            {t('timeline.complete.andNext')}
          </Button>
        </>
      }
    >
      <form
        id={formId}
        className={styles['form']}
        onSubmit={(e) => {
          e.preventDefault();
          send(true);
        }}
      >
        <ActivityForm
          draft={shown}
          onChange={(d) => {
            if (d.assigneeId !== shown.assigneeId) setAssigneeChosen(true);
            setDraft(d);
          }}
          line={activity.businessLineId}
          checked={checked}
        />
        {complete.error === null ? null : <ErrorMessage error={complete.error} messages={errors} />}
      </form>
    </Dialog>
  );
}
