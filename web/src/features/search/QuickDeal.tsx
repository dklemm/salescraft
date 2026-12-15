// "New deal" from anywhere (docs/SPEC.md R-5.1.16): the deal goes into a pipeline of the line the switcher
// shows (any line's under "All lines"). With one such pipeline the deal's form opens at once; with
// several the reader first chooses one; with none they are told how to get one (owners and admins: a
// link to set one up). Pipelines that fail to load show why, with nothing to set up. The form itself is the board's (deals/NewDeal).
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { usePipelines } from '../../api/catalogue';
import type { Me, Schemas } from '../../api/client';
import { useBusinessLines } from '../../api/queries';
import { Link } from '../../app/router';
import { Button, buttonClass, FormField, Select } from '../../ui/base';
import { ErrorMessage } from '../../ui/messages';
import { Dialog, DialogClose } from '../../ui/overlay';
import { mayConfigure } from '../../ui/people';
import { NewDeal } from '../deals/NewDeal';
import { FormDialog } from '../records/dialogs';
import { FALLBACK_CURRENCY } from '../records/money';
import { ALL_LINES } from '../shell/selectedLine';

/** The pipelines a new deal may go into: those of the line shown, or every one under "All lines". */
export function pipelinesFor(pipelines: readonly Schemas['Pipeline'][], line: string): Schemas['Pipeline'][] {
  return pipelines.filter((p) => line === ALL_LINES || p.businessLineId === line);
}

interface QuickDealProps {
  me: Me;
  /** The line the switcher shows. */
  line: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function QuickDeal({ me, line, open, onOpenChange }: QuickDealProps) {
  const { t } = useTranslation('search');
  const pipelines = usePipelines();
  const lines = useBusinessLines();
  const offered = pipelinesFor(pipelines.data ?? [], line);
  const [chosen, setChosen] = useState<string | null>(null);
  const [picked, setPicked] = useState('');
  // Until the reader picks one, the first (the pipelines may arrive after the dialog opened).
  const current = offered.some((p) => p.id === picked) ? picked : (offered[0]?.id ?? '');
  const only = offered.length === 1 ? offered[0] : undefined;
  const pipeline = only ?? offered.find((p) => p.id === chosen);

  if (pipelines.isPending) return null;
  // Pipelines that failed to load are not "none": the reader is told why, never sent to set one up.
  if (pipelines.isError) {
    return (
      <Dialog
        open={open}
        onOpenChange={onOpenChange}
        size="sm"
        title={t('quickAdd.pipeline.title')}
        footer={
          <DialogClose>
            <Button>{t('quickAdd.close')}</Button>
          </DialogClose>
        }
      >
        <ErrorMessage error={pipelines.error} />
      </Dialog>
    );
  }
  if (pipeline !== undefined) {
    const currency =
      lines.data?.find((l) => l.id === pipeline.businessLineId)?.defaultCurrency ?? FALLBACK_CURRENCY;
    return (
      <NewDeal
        key={pipeline.id}
        pipeline={pipeline}
        currency={currency}
        me={me}
        open={open}
        onOpenChange={onOpenChange}
      />
    );
  }
  if (offered.length === 0) {
    const admin = mayConfigure(me);
    return (
      <Dialog
        open={open}
        onOpenChange={onOpenChange}
        size="sm"
        title={t('quickAdd.pipeline.noneTitle')}
        description={t(admin ? 'quickAdd.pipeline.noneAdmin' : 'quickAdd.pipeline.noneMember')}
        footer={
          <>
            <DialogClose>
              <Button>{t('quickAdd.close')}</Button>
            </DialogClose>
            {admin ? (
              <Link
                to="/settings/lines"
                className={buttonClass({ variant: 'primary' })}
                onClick={() => {
                  onOpenChange(false);
                }}
              >
                {t('quickAdd.pipeline.setUp')}
              </Link>
            ) : null}
          </>
        }
      />
    );
  }
  const linesById = new Map((lines.data ?? []).map((l) => [l.id, l.name]));
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      size="sm"
      title={t('quickAdd.pipeline.title')}
      description={t('quickAdd.pipeline.description')}
      submitLabel={t('quickAdd.pipeline.submit')}
      busy={false}
      error={null}
      errors={{}}
      onSubmit={() => {
        setChosen(current);
      }}
    >
      <FormField label={t('quickAdd.pipeline.label')}>
        <Select
          value={current}
          onValueChange={setPicked}
          options={offered.map((p) => {
            const lineName = linesById.get(p.businessLineId);
            return {
              value: p.id,
              label:
                lineName === undefined
                  ? p.name
                  : t('quickAdd.pipeline.option', { pipeline: p.name, line: lineName }),
            };
          })}
        />
      </FormField>
    </FormDialog>
  );
}
