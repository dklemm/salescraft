// The deal page's editors (docs/SPEC.md R-3.6.2, R-5.1.14): its own fields, and its value's motion fields
// with the value live. Each sends only what changed, with the version read (If-Match), and nothing when
// nothing changed.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import { useToast } from '../../ui/overlay';
import { useInvalid } from '../records/useInvalid';
import { FormDialog } from '../records/dialogs';
import { dealChanges, type Deal } from './api';
import { dealDraft, DealFields, dealUpdateBody } from './DealFields';
import { useDealErrors } from './labels';
import { MotionForm } from './MotionForm';
import { motionFor, type Motion } from './motionValue';

interface EditorProps {
  deal: Deal;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function EditDeal({ deal, open, onOpenChange }: EditorProps) {
  const { t } = useTranslation('deals');
  const toast = useToast();
  const errors = useDealErrors();
  const invalid = useInvalid();
  const update = useCommand('/v1/commands/deal.update', dealChanges);
  const [draft, setDraft] = useState(() => dealDraft(deal));
  const [tried, setTried] = useState(false);
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      size="lg"
      title={t('edit.title', { title: deal.title })}
      submitLabel={t('common:save')}
      busy={update.isPending}
      error={update.error}
      errors={errors}
      onSubmit={() => {
        setTried(true);
        if (draft.title.trim() === '' || invalid.any) return;
        const body = dealUpdateBody(deal, draft);
        if (body === null) {
          onOpenChange(false);
          return;
        }
        update.mutate(
          { body, version: deal.version },
          {
            onSuccess: () => {
              toast.success(t('edit.saved'));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <DealFields
        draft={draft}
        onChange={setDraft}
        onValidity={invalid.set}
        line={deal.businessLineId}
        currency={deal.currency}
        titleMissing={tried && draft.title.trim() === ''}
      />
    </FormDialog>
  );
}

/** Whether two motions hold the same fields with the same values. */
export function sameMotion(a: Motion, b: Motion): boolean {
  const keys = new Set([...Object.keys(a), ...Object.keys(b)]) as Set<keyof Motion>;
  return [...keys].every((k) => a[k] === b[k]);
}

export function EditValue({ deal, open, onOpenChange }: EditorProps) {
  const { t } = useTranslation('deals');
  const toast = useToast();
  const errors = useDealErrors();
  const invalid = useInvalid();
  const update = useCommand('/v1/commands/deal.update', dealChanges);
  const [motion, setMotion] = useState<Motion>(() => ({ ...deal.motion }));
  const [currency, setCurrency] = useState(deal.currency);
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('value.editTitle', { title: deal.title })}
      submitLabel={t('common:save')}
      busy={update.isPending}
      error={update.error}
      errors={errors}
      onSubmit={() => {
        if (invalid.any) return;
        const sent = motionFor(deal.motionType, motion);
        if (sameMotion(sent, deal.motion) && currency === deal.currency) {
          onOpenChange(false);
          return;
        }
        // A given motion replaces every motion field (R-3.6.2), so it is sent whole; with a currency
        // change it carries the amounts in the new currency's places (R-3.6.2, #a72).
        update.mutate(
          {
            body: { dealId: deal.id, motion: sent, ...(currency !== deal.currency && { currency }) },
            version: deal.version,
          },
          {
            onSuccess: () => {
              toast.success(t('value.saved'));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <MotionForm
        type={deal.motionType}
        motion={motion}
        currency={currency}
        line={deal.businessLineId}
        winProbability={deal.winProbability}
        onChange={setMotion}
        onCurrency={setCurrency}
        onValidity={invalid.set}
      />
    </FormDialog>
  );
}
