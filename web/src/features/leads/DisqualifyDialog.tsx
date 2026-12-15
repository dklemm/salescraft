// "Disqualify" (docs/SPEC.md R-3.5.3, docs/assumptions/inbound.md#a13): a reason from the fixed list,
// required, and an optional note, sent as one lead.disqualify with the version read (If-Match). The lead
// leaves the list at once and comes back if the server refuses; a refusal is said in the dialog, which
// stays open; success closes it with a toast.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { FormField, Select, Textarea } from '../../ui/base';
import { useToast } from '../../ui/overlay';
import { FormDialog } from '../records/dialogs';
import { NOTE_MAX, REASONS, useLeadMove, type DisqualifyReason, type Lead } from './api';
import { useLeadErrors, useLeadLabels } from './labels';

interface DisqualifyDialogProps {
  lead: Pick<Lead, 'id' | 'title' | 'version'>;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function DisqualifyDialog({ lead, open, onOpenChange }: DisqualifyDialogProps) {
  const { t } = useTranslation('leads');
  const toast = useToast();
  const labels = useLeadLabels();
  const errors = useLeadErrors();
  const disqualify = useLeadMove('/v1/commands/lead.disqualify');
  const [reason, setReason] = useState<DisqualifyReason | ''>('');
  const [note, setNote] = useState('');
  const [tried, setTried] = useState(false);
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('disqualify.title', { title: lead.title })}
      description={t('disqualify.description')}
      submitLabel={t('disqualify.submit')}
      busy={disqualify.isPending}
      error={disqualify.error}
      errors={errors}
      onSubmit={() => {
        setTried(true);
        if (reason === '') return;
        const text = note.trim();
        disqualify.mutate(
          {
            leadId: lead.id,
            patch: { status: 'disqualified' },
            call: {
              body: { leadId: lead.id, reason, ...(text !== '' && { note: text }) },
              version: lead.version,
            },
          },
          {
            onSuccess: () => {
              toast.success(t('disqualify.done', { title: lead.title }));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <FormField
        label={t('disqualify.reason')}
        error={tried && reason === '' ? t('disqualify.reasonRequired') : undefined}
      >
        <Select
          options={REASONS.map((r) => ({ value: r, label: labels.reason(r) }))}
          value={reason}
          placeholder={t('disqualify.reasonChoose')}
          aria-required="true"
          onValueChange={(value) => {
            setReason(REASONS.find((r) => r === value) ?? '');
          }}
        />
      </FormField>
      <FormField label={t('disqualify.note')} hint={t('disqualify.noteHint')}>
        <Textarea
          value={note}
          maxLength={NOTE_MAX}
          rows={3}
          onChange={(e) => {
            setNote(e.target.value);
          }}
        />
      </FormField>
    </FormDialog>
  );
}
