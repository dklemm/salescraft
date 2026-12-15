// "Mark as lost" (docs/SPEC.md R-3.6.5, docs/assumptions/crm-core.md#a2): one of the workspace's lost
// reasons, required, and an optional comment, sent as one deal.lose with the version read (If-Match). A
// refusal is said in the dialog, which stays open; success closes it with a toast.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand, useLostReasons } from '../../api/catalogue';
import { Link } from '../../app/router';
import { FormField, Select, Textarea } from '../../ui/base';
import { mayConfigure } from '../../ui/people';
import { useToast } from '../../ui/overlay';
import type { Me } from '../../api/client';
import { FormDialog } from '../records/dialogs';
import { dealChanges } from './api';
import styles from './Deals.module.css';
import { useDealErrors } from './labels';

/** The most characters a comment on a loss has (R-3.6.5). */
export const COMMENT_MAX = 1000;

interface LostDialogProps {
  deal: { id: string; title: string; version: number };
  me: Me;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function LostDialog({ deal, me, open, onOpenChange }: LostDialogProps) {
  const { t } = useTranslation('deals');
  const toast = useToast();
  const errors = useDealErrors();
  const reasons = useLostReasons();
  const lose = useCommand('/v1/commands/deal.lose', dealChanges);
  const [reason, setReason] = useState('');
  const [comment, setComment] = useState('');
  const [tried, setTried] = useState(false);
  const offered = reasons.data ?? [];
  const none = reasons.isSuccess && offered.length === 0;
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('lost.title', { title: deal.title })}
      description={t('lost.description')}
      submitLabel={t('lost.submit')}
      busy={lose.isPending}
      error={lose.error}
      errors={errors}
      onSubmit={() => {
        setTried(true);
        if (reason === '') return;
        const text = comment.trim();
        lose.mutate(
          {
            body: { dealId: deal.id, lostReasonId: reason, ...(text !== '' && { comment: text }) },
            version: deal.version,
          },
          {
            onSuccess: () => {
              toast.success(t('lost.done', { title: deal.title }));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <FormField
        label={t('lost.reason')}
        error={tried && reason === '' ? t('lost.reasonRequired') : undefined}
      >
        <Select
          options={offered.map((r) => ({ value: r.id, label: r.label }))}
          value={reason}
          placeholder={t('lost.reasonChoose')}
          aria-required="true"
          disabled={reasons.isPending}
          onValueChange={setReason}
        />
      </FormField>
      {none ? (
        <p className={styles['muted']}>
          {t('lost.noReasons')}{' '}
          {mayConfigure(me) ? (
            <Link to="/settings/lost-reasons" className={styles['link']}>
              {t('lost.addReasons')}
            </Link>
          ) : null}
        </p>
      ) : null}
      <FormField label={t('lost.comment')} hint={t('lost.commentHint')}>
        <Textarea
          value={comment}
          maxLength={COMMENT_MAX}
          rows={3}
          onChange={(e) => {
            setComment(e.target.value);
          }}
        />
      </FormField>
    </FormDialog>
  );
}
