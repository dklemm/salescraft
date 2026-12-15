// "Convert to deal" (docs/proposals/inbound.md §3 "Web", docs/SPEC.md R-3.5.4, R-5.1.18): the pipeline (the
// lead's target pipeline, else the line's first), the stage (the first), the deal's title (the lead's),
// its currency and the value fields of the pipeline's motion type with the value live, as "New deal"
// takes them (crm-core's deal form), and the line's deal fields. One lead.convert with the version read
// (If-Match); then "Open deal" leads to the deal it opened. A refusal is said in the dialog, which stays
// open.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand, useCustomFields, usePipelines } from '../../api/catalogue';
import type { Schemas } from '../../api/client';
import { useBusinessLines } from '../../api/queries';
import { useRouter } from '../../app/router';
import { Button, FormField, Select, TextInput } from '../../ui/base';
import { Dialog, DialogClose, useToast } from '../../ui/overlay';
import { dealPath } from '../deals/api';
import { TITLE_MAX } from '../deals/DealFields';
import { MotionForm } from '../deals/MotionForm';
import { motionFor, type Motion } from '../deals/motionValue';
import { CustomFieldInput } from '../records/CustomFieldInput';
import { FormDialog } from '../records/dialogs';
import { FALLBACK_CURRENCY } from '../records/money';
import { useInvalid } from '../records/useInvalid';
import { leadChanges, type Lead } from './api';
import styles from './Leads.module.css';
import { useLeadErrors } from './labels';

interface ConvertDialogProps {
  lead: Pick<Lead, 'id' | 'title' | 'version' | 'businessLineId' | 'targetPipelineId'>;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

/** The pipeline a conversion starts with: the lead's target pipeline when it is offered, else the first. */
export function startPipeline(
  pipelines: readonly Schemas['Pipeline'][],
  target: string | undefined,
): Schemas['Pipeline'] | undefined {
  return pipelines.find((p) => p.id === target) ?? pipelines[0];
}

export function ConvertDialog({ lead, open, onOpenChange }: ConvertDialogProps) {
  const { t } = useTranslation('leads');
  const { navigate } = useRouter();
  const toast = useToast();
  const errors = useLeadErrors();
  const invalid = useInvalid();
  const convert = useCommand('/v1/commands/lead.convert', leadChanges);
  const pipelines = usePipelines(lead.businessLineId);
  const lines = useBusinessLines();
  const fields = useCustomFields('deal', lead.businessLineId);
  const lineCurrency =
    lines.data?.find((l) => l.id === lead.businessLineId)?.defaultCurrency ?? FALLBACK_CURRENCY;
  const offered = (pipelines.data ?? []).filter((p) => p.businessLineId === lead.businessLineId);
  const [chosen, setChosen] = useState<string | null>(null);
  const pipeline = offered.find((p) => p.id === chosen) ?? startPipeline(offered, lead.targetPipelineId);
  const [stage, setStage] = useState<string | null>(null);
  const stageId = pipeline?.stages.find((s) => s.id === stage)?.id ?? pipeline?.stages[0]?.id;
  const [title, setTitle] = useState(lead.title);
  const [motion, setMotion] = useState<Motion>({});
  const [currency, setCurrency] = useState<string | null>(null);
  const [custom, setCustom] = useState<Record<string, unknown>>({});
  const [tried, setTried] = useState(false);
  const [deal, setDeal] = useState<Schemas['Deal'] | null>(null);
  const dealCurrency = currency ?? lineCurrency;
  const titleMissing = tried && title.trim() === '';
  const probability = pipeline?.stages.find((s) => s.id === stageId)?.winProbability ?? 0;

  if (deal !== null) {
    return (
      <Dialog
        open={open}
        onOpenChange={onOpenChange}
        size="sm"
        title={t('convert.doneTitle', { title: deal.title })}
        description={t('convert.doneText')}
        footer={
          <>
            <DialogClose>
              <Button>{t('convert.stay')}</Button>
            </DialogClose>
            <Button
              variant="primary"
              onClick={() => {
                onOpenChange(false);
                navigate(dealPath(deal.id));
              }}
            >
              {t('convert.openDeal')}
            </Button>
          </>
        }
      />
    );
  }

  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      size="lg"
      title={t('convert.title', { title: lead.title })}
      description={t('convert.description')}
      submitLabel={t('convert.submit')}
      busy={convert.isPending}
      error={convert.error}
      errors={errors}
      onSubmit={() => {
        setTried(true);
        if (pipeline === undefined || title.trim() === '' || invalid.any) return;
        const sent = motionFor(pipeline.motionType, motion);
        const values = Object.fromEntries(Object.entries(custom).filter(([, v]) => v !== null));
        convert.mutate(
          {
            body: {
              leadId: lead.id,
              pipelineId: pipeline.id,
              ...(stageId !== undefined && { stageId }),
              ...(title.trim() !== lead.title && { title: title.trim() }),
              ...(dealCurrency !== lineCurrency && { currency: dealCurrency }),
              ...(Object.keys(sent).length > 0 && { motion: sent }),
              ...(Object.keys(values).length > 0 && { custom: values }),
            },
            version: lead.version,
          },
          {
            onSuccess: (converted) => {
              toast.success(t('convert.done', { title: lead.title }));
              setDeal(converted.deal);
            },
          },
        );
      }}
    >
      {pipelines.isSuccess && pipeline === undefined ? (
        <p role="alert" className={styles['muted']}>
          {t('convert.noPipeline')}
        </p>
      ) : null}
      <div className={styles['columnsForm']}>
        <div className={styles['form']}>
          <FormField
            label={t('convert.dealTitle')}
            error={titleMissing ? t('convert.titleRequired') : undefined}
          >
            <TextInput
              value={title}
              aria-required="true"
              maxLength={TITLE_MAX}
              onChange={(e) => {
                setTitle(e.target.value);
              }}
            />
          </FormField>
          <FormField label={t('convert.pipeline')}>
            <Select
              value={pipeline?.id ?? ''}
              placeholder={t('convert.pipelineChoose')}
              disabled={offered.length === 0}
              options={offered.map((p) => ({ value: p.id, label: p.name }))}
              onValueChange={(id) => {
                if (id === pipeline?.id) return;
                // Another pipeline may be of another motion type: its value fields start empty.
                setChosen(id);
                setStage(null);
                setMotion({});
                invalid.reset();
              }}
            />
          </FormField>
          <FormField label={t('convert.stage')}>
            <Select
              value={stageId ?? ''}
              disabled={pipeline === undefined}
              options={(pipeline?.stages ?? []).map((s) => ({ value: s.id, label: s.name }))}
              onValueChange={setStage}
            />
          </FormField>
          {(fields.data ?? []).map((field) => (
            <CustomFieldInput
              key={field.key}
              field={field}
              value={custom[field.key] ?? null}
              currency={dealCurrency}
              onChange={(value, valid) => {
                invalid.set(`custom.${field.key}`, valid);
                setCustom((c) => ({ ...c, [field.key]: value }));
              }}
            />
          ))}
        </div>
        {pipeline === undefined ? null : (
          <MotionForm
            key={pipeline.id}
            type={pipeline.motionType}
            motion={motion}
            currency={dealCurrency}
            line={lead.businessLineId}
            winProbability={probability}
            onChange={setMotion}
            onCurrency={setCurrency}
            onValidity={invalid.set}
          />
        )}
      </div>
    </FormDialog>
  );
}
