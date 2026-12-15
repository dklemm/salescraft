// An activity's fields as a form (docs/SPEC.md R-3.7.2): its type, subject, the day it is due and an
// optional time on the reader's clock, the member it is assigned to and a description.
import { useTranslation } from 'react-i18next';

import { useActivityTypes } from '../../api/catalogue';
import { FormField, Select, Textarea, TextInput } from '../../ui/base';
import { OwnerPicker } from '../records/OwnerPicker';
import { dueProblem, type ActivityDraft } from './activityDraft';
import { BUILT_IN_TYPES, useTypeName } from '../records/activityTypes';
import styles from './Timeline.module.css';

interface ActivityFormProps {
  draft: ActivityDraft;
  onChange: (draft: ActivityDraft) => void;
  /** The record's business line: only members who may work in it are offered as assignees. */
  line?: string | undefined;
  /** Show what is wrong with the day or time (after a first try to send). */
  checked: boolean;
}

export function ActivityForm({ draft, onChange, line, checked }: ActivityFormProps) {
  const { t } = useTranslation('common');
  const types = useActivityTypes();
  const typeName = useTypeName();
  const keys = [...BUILT_IN_TYPES, ...(types.data ?? []).filter((x) => !x.builtIn).map((x) => x.key)];
  // A type no longer offered (archived since) stays shown while the draft holds it.
  if (!keys.includes(draft.type)) keys.push(draft.type);
  const set = <K extends keyof ActivityDraft>(key: K, value: ActivityDraft[K]) => {
    onChange({ ...draft, [key]: value });
  };
  const problem = checked ? dueProblem(draft) : null;
  return (
    <>
      <div className={styles['pair']}>
        <FormField label={t('timeline.activity.type')}>
          <Select
            options={keys.map((k) => ({ value: k, label: typeName(k) }))}
            value={draft.type}
            onValueChange={(type) => {
              set('type', type);
            }}
          />
        </FormField>
        <FormField label={t('timeline.activity.subject')}>
          <TextInput
            required
            maxLength={200}
            value={draft.subject}
            onChange={(e) => {
              set('subject', e.target.value);
            }}
          />
        </FormField>
      </div>
      <div className={styles['pair']}>
        <FormField
          label={t('timeline.activity.date')}
          hint={t('records.date.hint')}
          error={problem === 'date' ? t('records.date.invalid') : undefined}
        >
          <TextInput
            required
            inputMode="numeric"
            placeholder={t('records.date.placeholder')}
            value={draft.date}
            onChange={(e) => {
              set('date', e.target.value.trim());
            }}
          />
        </FormField>
        <FormField
          label={t('timeline.activity.time')}
          hint={t('timeline.activity.timeHint')}
          error={problem === 'time' ? t('timeline.activity.timeInvalid') : undefined}
        >
          <TextInput
            inputMode="numeric"
            placeholder={t('timeline.activity.timePlaceholder')}
            value={draft.time}
            onChange={(e) => {
              set('time', e.target.value.trim());
            }}
          />
        </FormField>
      </div>
      <OwnerPicker
        label={t('timeline.activity.assignee')}
        value={draft.assigneeId}
        line={line}
        onChange={(assigneeId) => {
          set('assigneeId', assigneeId);
        }}
      />
      <FormField label={t('timeline.activity.body')}>
        <Textarea
          rows={2}
          maxLength={20000}
          value={draft.body}
          onChange={(e) => {
            set('body', e.target.value);
          }}
        />
      </FormField>
    </>
  );
}
