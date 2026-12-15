// "New activity" from anywhere (docs/SPEC.md R-5.1.16): an activity about a person, an organisation or
// both (R-3.7.2 needs at least one link; a deal's activities are added on the deal's page), with the
// fields of the composer's activity form. One activity.create; Today and the timelines then show it.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import type { Me } from '../../api/client';
import { useToast } from '../../ui/overlay';
import { FormDialog } from '../records/dialogs';
import { RecordPicker } from '../records/RecordPicker';
import { activityFields, dueProblem, newActivity, type ActivityDraft } from '../timeline/activityDraft';
import { ActivityForm } from '../timeline/ActivityForm';
import { activityChanges } from '../timeline/api';
import { useTimelineErrors } from '../timeline/labels';
import styles from './Search.module.css';

interface QuickActivityProps {
  me: Me;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function QuickActivity({ me, open, onOpenChange }: QuickActivityProps) {
  const { t } = useTranslation('search');
  const toast = useToast();
  const errors = useTimelineErrors();
  const create = useCommand('/v1/commands/activity.create', activityChanges);
  const [draft, setDraft] = useState<ActivityDraft>(() => newActivity(me.user.id));
  const [person, setPerson] = useState<string | null>(null);
  const [organisation, setOrganisation] = useState<string | null>(null);
  const [checked, setChecked] = useState(false);
  const unlinked = person === null && organisation === null;
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      size="lg"
      title={t('quickAdd.activityDialog.title')}
      submitLabel={t('quickAdd.activityDialog.submit')}
      busy={create.isPending}
      error={create.error}
      errors={errors}
      onSubmit={() => {
        setChecked(true);
        if (unlinked || draft.subject.trim() === '' || dueProblem(draft) !== null) return;
        create.mutate(
          {
            body: {
              ...activityFields(draft),
              ...(person !== null && { personId: person }),
              ...(organisation !== null && { organisationId: organisation }),
            },
          },
          {
            onSuccess: () => {
              toast.success(t('quickAdd.activityDialog.done', { subject: draft.subject.trim() }));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <fieldset className={styles['about']}>
        <legend className={styles['legend']}>{t('quickAdd.activityDialog.about')}</legend>
        <RecordPicker
          kind="person"
          label={t('quickAdd.activityDialog.person')}
          value={person}
          onChange={setPerson}
        />
        <RecordPicker
          kind="organisation"
          label={t('quickAdd.activityDialog.organisation')}
          value={organisation}
          onChange={setOrganisation}
        />
        <p
          className={checked && unlinked ? styles['problem'] : styles['hint']}
          role={checked && unlinked ? 'alert' : undefined}
        >
          {checked && unlinked
            ? t('quickAdd.activityDialog.aboutMissing')
            : t('quickAdd.activityDialog.aboutHint')}
        </p>
      </fieldset>
      <ActivityForm draft={draft} onChange={setDraft} checked={checked} />
    </FormDialog>
  );
}
