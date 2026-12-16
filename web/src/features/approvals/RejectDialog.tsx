// Rejecting a proposal (docs/SPEC.md R-3.13.7, R-5.1.24): an optional reason the agent may read, in a
// dialog that says a refusal inline and stays open; a rejection closes it with a toast.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { FormField, Textarea } from '../../ui/base';
import { useToast } from '../../ui/overlay';
import { FormDialog } from '../records/dialogs';
import { REASON_MAX, useReject, type ListedProposal } from './api';
import { useCommandWords, useDecisionErrors } from './labels';

export function RejectDialog({
  proposal,
  open,
  onOpenChange,
}: {
  proposal: ListedProposal;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('approvals');
  const words = useCommandWords();
  const errors = useDecisionErrors();
  const toast = useToast();
  const reject = useReject();
  const [reason, setReason] = useState('');
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('rejectDialog.title', { command: words(proposal.command) })}
      description={t('rejectDialog.description', { agent: proposal.agentName })}
      submitLabel={t('rejectDialog.submit')}
      busy={reject.isPending}
      error={reject.error}
      errors={errors}
      onSubmit={() => {
        reject.mutate(
          { proposalId: proposal.id, reason },
          {
            onSuccess: () => {
              toast.success(t('rejected', { command: words(proposal.command) }));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <FormField label={t('rejectDialog.reason')} hint={t('rejectDialog.reasonHint')}>
        <Textarea
          rows={3}
          maxLength={REASON_MAX}
          value={reason}
          onChange={(e) => {
            setReason(e.target.value);
          }}
        />
      </FormField>
    </FormDialog>
  );
}
