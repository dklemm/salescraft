// "Add lead", the inbox's quick add (docs/SPEC.md R-3.5.1, R-5.1.18): the line (the one the switcher
// shows, else the first), a person by name and email (matched by the email or created, as person.create
// does), an existing organisation, or both; a title (else the person's name, else the organisation's) and
// the owner (the reader by default). One lead.create; the lead lands in the line's "New" tab.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import type { Me } from '../../api/client';
import { useBusinessLines } from '../../api/queries';
import { FormField, Select, TextInput } from '../../ui/base';
import { useToast } from '../../ui/overlay';
import { TITLE_MAX } from '../deals/DealFields';
import { FormDialog } from '../records/dialogs';
import { OwnerPicker } from '../records/OwnerPicker';
import { RecordPicker } from '../records/RecordPicker';
import { ALL_LINES } from '../shell/selectedLine';
import { leadChanges } from './api';
import { useLeadErrors } from './labels';

interface NewLeadProps {
  me: Me;
  /** The line the switcher shows, or "all". */
  line: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function NewLead({ me, line: selected, open, onOpenChange }: NewLeadProps) {
  const { t } = useTranslation('leads');
  const toast = useToast();
  const errors = useLeadErrors();
  const lines = useBusinessLines();
  const create = useCommand('/v1/commands/lead.create', leadChanges);
  const [chosen, setChosen] = useState<string | null>(selected === ALL_LINES ? null : selected);
  const line = chosen ?? lines.data?.[0]?.id ?? '';
  const [name, setName] = useState('');
  const [email, setEmail] = useState('');
  const [organisation, setOrganisation] = useState<string | null>(null);
  const [title, setTitle] = useState('');
  const [owner, setOwner] = useState<string | null>(me.user.id);
  const [tried, setTried] = useState(false);
  const person = name.trim();
  const address = email.trim();
  const nobody = person === '' && organisation === null;
  const nameMissing = person === '' && address !== '';
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('new.title')}
      description={t('new.description')}
      submitLabel={t('new.submit')}
      busy={create.isPending}
      error={create.error}
      errors={errors}
      onSubmit={() => {
        setTried(true);
        if (line === '' || nobody || nameMissing) return;
        const text = title.trim();
        create.mutate(
          {
            body: {
              businessLineId: line,
              ...(person !== '' && {
                person: { name: person, ...(address !== '' && { emails: [address] }) },
              }),
              ...(organisation !== null && { organisationId: organisation }),
              ...(text !== '' && { title: text }),
              ...(owner !== null && { ownerId: owner }),
            },
          },
          {
            onSuccess: (lead) => {
              toast.success(t('new.done', { title: lead.title }));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <FormField label={t('new.line')}>
        <Select
          value={line}
          disabled={lines.isPending}
          options={(lines.data ?? []).map((l) => ({ value: l.id, label: l.name }))}
          onValueChange={setChosen}
        />
      </FormField>
      <FormField label={t('new.personName')} error={tried && nameMissing ? t('new.nameRequired') : undefined}>
        <TextInput
          value={name}
          autoComplete="off"
          onChange={(e) => {
            setName(e.target.value);
          }}
        />
      </FormField>
      <FormField label={t('new.email')} hint={t('new.emailHint')}>
        <TextInput
          type="email"
          value={email}
          autoComplete="off"
          onChange={(e) => {
            setEmail(e.target.value);
          }}
        />
      </FormField>
      <RecordPicker
        kind="organisation"
        label={t('new.organisation')}
        value={organisation}
        onChange={setOrganisation}
      />
      {tried && nobody ? (
        <p role="alert" className="error">
          {t('new.someoneRequired')}
        </p>
      ) : null}
      <FormField label={t('new.leadTitle')} hint={t('new.titleHint')}>
        <TextInput
          value={title}
          maxLength={TITLE_MAX}
          onChange={(e) => {
            setTitle(e.target.value);
          }}
        />
      </FormField>
      <OwnerPicker
        label={t('new.owner')}
        line={line === '' ? undefined : line}
        value={owner}
        onChange={setOwner}
      />
    </FormDialog>
  );
}
