// "Assign" (docs/SPEC.md R-3.5.2, R-5.1.18): the lead's owner, a member who may work in its line, or
// nobody; one lead.update with the version read (If-Match), shown at once and put back on a refusal.
// Choosing the owner it has sends nothing.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useToast } from '../../ui/overlay';
import { FormDialog } from '../records/dialogs';
import { OwnerPicker } from '../records/OwnerPicker';
import { NIL_ID } from '../records/updates';
import { useLeadMove, type Lead } from './api';
import { useLeadErrors } from './labels';

interface AssignDialogProps {
  lead: Pick<Lead, 'id' | 'title' | 'version' | 'ownerId' | 'businessLineId'>;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function AssignDialog({ lead, open, onOpenChange }: AssignDialogProps) {
  const { t } = useTranslation('leads');
  const toast = useToast();
  const errors = useLeadErrors();
  const assign = useLeadMove('/v1/commands/lead.update');
  const [owner, setOwner] = useState<string | null>(lead.ownerId ?? null);
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      size="sm"
      title={t('assign.title', { title: lead.title })}
      submitLabel={t('assign.submit')}
      busy={assign.isPending}
      error={assign.error}
      errors={errors}
      onSubmit={() => {
        if (owner === (lead.ownerId ?? null)) {
          onOpenChange(false);
          return;
        }
        assign.mutate(
          {
            leadId: lead.id,
            patch: { ownerId: owner },
            call: { body: { leadId: lead.id, ownerId: owner ?? NIL_ID }, version: lead.version },
          },
          {
            onSuccess: () => {
              toast.success(t('assign.done', { title: lead.title }));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <OwnerPicker label={t('assign.owner')} line={lead.businessLineId} value={owner} onChange={setOwner} />
    </FormDialog>
  );
}
