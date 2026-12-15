// "New deal" on the board (docs/proposals/crm-core.md §3.5, docs/SPEC.md R-3.6.1): a deal in the pipeline
// shown, in the stage chosen (the first by default), at the top of its column; its own fields, and its
// motion's with the value live. One deal.create; the board then shows it.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import type { Me, Schemas } from '../../api/client';
import { FormField, Select } from '../../ui/base';
import { useToast } from '../../ui/overlay';
import { useInvalid } from '../records/useInvalid';
import { FormDialog } from '../records/dialogs';
import { dealChanges } from './api';
import { dealCreateFields, DealFields, newDealDraft } from './DealFields';
import styles from './Deals.module.css';
import { useDealErrors } from './labels';
import { MotionForm } from './MotionForm';
import { motionFor, type Motion } from './motionValue';

interface NewDealProps {
  pipeline: Schemas['Pipeline'];
  /** The pipeline's line's default currency. */
  currency: string;
  me: Me;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function NewDeal({ pipeline, currency: lineCurrency, me, open, onOpenChange }: NewDealProps) {
  const { t } = useTranslation('deals');
  const toast = useToast();
  const errors = useDealErrors();
  const invalid = useInvalid();
  const create = useCommand('/v1/commands/deal.create', dealChanges);
  // The reader owns a new deal unless they choose another member (R-3.6.1); the board shows only lines
  // they may work in (R-2.6), so they may own it.
  const [draft, setDraft] = useState(() => newDealDraft(me.user.id));
  const [stage, setStage] = useState(pipeline.stages[0]?.id ?? '');
  const [motion, setMotion] = useState<Motion>({});
  const [currency, setCurrency] = useState(lineCurrency);
  const [tried, setTried] = useState(false);
  const titleMissing = tried && draft.title.trim() === '';
  const probability = pipeline.stages.find((s) => s.id === stage)?.winProbability ?? 0;
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      size="lg"
      title={t('new.title', { pipeline: pipeline.name })}
      submitLabel={t('new.submit')}
      busy={create.isPending}
      error={create.error}
      errors={errors}
      onSubmit={() => {
        setTried(true);
        if (draft.title.trim() === '' || invalid.any) return;
        const sent = motionFor(pipeline.motionType, motion);
        create.mutate(
          {
            body: {
              pipelineId: pipeline.id,
              ...(stage !== '' && { stageId: stage }),
              ...dealCreateFields(draft),
              ...(currency !== lineCurrency && { currency }),
              ...(Object.keys(sent).length > 0 && { motion: sent }),
            },
          },
          {
            onSuccess: (deal) => {
              toast.success(t('new.done', { title: deal.title }));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <div className={styles['columnsForm']}>
        <div className={styles['form']}>
          <DealFields
            draft={draft}
            onChange={setDraft}
            onValidity={invalid.set}
            line={pipeline.businessLineId}
            currency={currency}
            titleMissing={titleMissing}
          />
          <FormField label={t('fields.stage')}>
            <Select
              value={stage}
              options={pipeline.stages.map((s) => ({ value: s.id, label: s.name }))}
              onValueChange={setStage}
            />
          </FormField>
        </div>
        <MotionForm
          type={pipeline.motionType}
          motion={motion}
          currency={currency}
          line={pipeline.businessLineId}
          winProbability={probability}
          onChange={setMotion}
          onCurrency={setCurrency}
          onValidity={invalid.set}
        />
      </div>
    </FormDialog>
  );
}
