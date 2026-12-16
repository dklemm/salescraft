// The fields of an agent, the same when it is created (AgentsPage's drawer) and edited (AgentPage's
// dialog; docs/SPEC.md R-3.13.3, R-5.1.23): its name, what it does, and its business lines, all of them
// or chosen ones, at least one.
import { useTranslation } from 'react-i18next';

import type { Schemas } from '../../api/client';
import { useBusinessLines } from '../../api/queries';
import { FormField, Textarea, TextInput } from '../../ui/base';
import { AccessPicker } from '../members/AccessPicker';
import { AGENT_NAME_MAX, DESCRIPTION_MAX } from './api';
import styles from './Agents.module.css';

export interface AgentDraft {
  name: string;
  description: string;
  access: Schemas['Access'];
}

/** Whether the draft gives the agent no line at all: chosen lines, but none chosen. */
export function lacksLines(draft: Pick<AgentDraft, 'access'>): boolean {
  return !draft.access.allLines && draft.access.businessLines.length === 0;
}

export function AgentFields({
  value,
  onChange,
}: {
  value: AgentDraft;
  onChange: (next: AgentDraft) => void;
}) {
  const { t } = useTranslation('agents');
  const lines = useBusinessLines();
  return (
    <>
      <FormField label={t('form.name')} hint={t('form.nameHint')}>
        <TextInput
          required
          maxLength={AGENT_NAME_MAX}
          value={value.name}
          onChange={(e) => {
            onChange({ ...value, name: e.target.value });
          }}
        />
      </FormField>
      <FormField label={t('form.description')} hint={t('form.descriptionHint')}>
        <Textarea
          rows={3}
          maxLength={DESCRIPTION_MAX}
          value={value.description}
          onChange={(e) => {
            onChange({ ...value, description: e.target.value });
          }}
        />
      </FormField>
      <AccessPicker
        value={value.access}
        onChange={(access) => {
          onChange({ ...value, access });
        }}
        lines={lines.data ?? []}
      />
      {lacksLines(value) ? <p className={styles['muted']}>{t('form.chooseLine')}</p> : null}
    </>
  );
}
