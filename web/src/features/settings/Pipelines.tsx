import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { catalogueKeys, useCommand, usePipelines, type MotionType } from '../../api/catalogue';
import type { Schemas } from '../../api/client';
import { useBusinessLines } from '../../api/queries';
import { Link, useSearchParams } from '../../app/router';
import { Badge, Button, buttonClass, Card, FormField, RadioGroup, Select, TextInput } from '../../ui/base';
import { EmptyState, Table, type Column } from '../../ui/data';
import { Confirm, useToast } from '../../ui/overlay';
import { ApiError } from '../../api/client';
import { useLocale } from '../../i18n/useLocale';
import { ErrorMessage } from '../../ui/messages';
import { ALL_LINES, useSelectedLine } from '../shell/selectedLine';
import { MOTION_TYPES, TEMPLATES, useSettingsErrors, useSettingsLabels, type Template } from './labels';
import { FormDialog, RowMenu, useDialog } from '../records/dialogs';
import { ArchiveConfirm, moved, OrderedRowMenu, RenameDialog, Section } from './parts';
import styles from './Settings.module.css';

type Pipeline = Schemas['Pipeline'];
type Stage = Schemas['Stage'];

const changes = [catalogueKeys.pipelines] as const;

/**
 * Pipelines and their stages, one business line at a time (docs/SPEC.md R-3.2.4 to R-3.2.6, R-5.1.8):
 * the line is chosen above (kept in the address as `?line=`; the line switcher's by default); a new
 * pipeline from a template; each pipeline renamed or archived, its stages added, changed, moved up or
 * down and deleted (a stage with deals only with another stage for them).
 */
export function Pipelines() {
  const { t } = useTranslation('shell');
  const [params, setParams] = useSearchParams();
  const selected = useSelectedLine();
  const lines = useBusinessLines();
  const inUse = lines.data ?? [];
  const wanted = params.get('line') ?? (selected.line === ALL_LINES ? undefined : selected.line);
  const line = inUse.find((l) => l.id === wanted) ?? inUse[0];
  const dialog = useDialog<null>();
  if (lines.isPending) return null;
  if (lines.isError) return <ErrorMessage error={lines.error} />;
  if (line === undefined) {
    return (
      <EmptyState
        title={t('settings.pipelines.noLineTitle')}
        description={t('settings.pipelines.noLineText')}
        action={
          <Link to="/settings/lines" className={buttonClass({ variant: 'primary' })}>
            {t('settings.lines.new')}
          </Link>
        }
      />
    );
  }
  return (
    <Section
      id="settings-pipelines"
      title={t('settings.pipelines.title')}
      description={t('settings.pipelines.description')}
      action={
        <Button
          variant="primary"
          onClick={() => {
            dialog.show(null);
          }}
        >
          {t('settings.pipelines.new')}
        </Button>
      }
    >
      <FormField label={t('settings.pipelines.line')} className={styles['row']}>
        <Select
          value={line.id}
          options={inUse.map((l) => ({ value: l.id, label: l.name }))}
          onValueChange={(id) => {
            setParams({ line: id });
          }}
        />
      </FormField>
      <LinePipelines
        line={line}
        onCreate={() => {
          dialog.show(null);
        }}
      />
      <PipelineDialog key={dialog.session} open={dialog.open} onOpenChange={dialog.setOpen} line={line} />
    </Section>
  );
}

function LinePipelines({ line, onCreate }: { line: Schemas['BusinessLine']; onCreate: () => void }) {
  const { t } = useTranslation('shell');
  const pipelines = usePipelines(line.id);
  if (pipelines.isPending) return <p className={styles['muted']}>{t('common:loading')}</p>;
  if (pipelines.isError) return <ErrorMessage error={pipelines.error} />;
  if (pipelines.data.length === 0) {
    return (
      <EmptyState
        headingLevel={3}
        title={t('settings.pipelines.emptyTitle', { line: line.name })}
        description={t('settings.pipelines.emptyText')}
        action={
          <Button variant="primary" onClick={onCreate}>
            {t('settings.pipelines.new')}
          </Button>
        }
      />
    );
  }
  return (
    <>
      {pipelines.data.map((p) => (
        <PipelineCard key={p.id} pipeline={p} />
      ))}
    </>
  );
}

/** One pipeline: its name and motion, its actions, and the stage editor. */
function PipelineCard({ pipeline }: { pipeline: Pipeline }) {
  const { t } = useTranslation('shell');
  const { locale } = useLocale();
  const percent = new Intl.NumberFormat(locale, { style: 'percent' });
  const labels = useSettingsLabels();
  const errors = useSettingsErrors();
  const rename = useDialog<null>();
  const archive = useDialog<null>();
  const stage = useDialog<Stage>();
  const remove = useDialog<Stage>();
  const reorder = useCommand('/v1/commands/stage.reorder', changes);
  const headingId = `pipeline-${pipeline.id}`;
  const ids = pipeline.stages.map((s) => s.id);
  const columns: Column<Stage>[] = [
    { key: 'name', header: t('settings.stages.name'), cell: (s) => s.name },
    {
      key: 'probability',
      header: t('settings.stages.probability'),
      numeric: true,
      cell: (s) => percent.format(s.winProbability / 100),
    },
    {
      key: 'rotting',
      header: t('settings.stages.rotting'),
      numeric: true,
      cell: (s) =>
        s.rottingDays === 0
          ? t('settings.stages.never')
          : t('settings.stages.days', { count: s.rottingDays }),
    },
  ];
  return (
    <Card className={styles['pipeline']} aria-labelledby={headingId} role="region">
      <div className={styles['pipelineHead']}>
        <div className={styles['row']}>
          <h3 id={headingId} className={styles['subheading']}>
            {pipeline.name}
          </h3>
          <Badge>{labels.motion(pipeline.motionType)}</Badge>
        </div>
        <div className={styles['row']}>
          <Button
            size="sm"
            onClick={() => {
              stage.show(null);
            }}
          >
            {t('settings.stages.new')}
          </Button>
          <RowMenu
            name={pipeline.name}
            actions={[
              {
                label: t('settings.rename'),
                onSelect: () => {
                  rename.show(null);
                },
              },
              {
                label: t('settings.archive'),
                onSelect: () => {
                  archive.show(null);
                },
              },
            ]}
          />
        </div>
      </div>
      {reorder.isError ? <ErrorMessage error={reorder.error} messages={errors} /> : null}
      <Table
        caption={t('settings.stages.caption', { pipeline: pipeline.name })}
        columns={columns}
        rows={pipeline.stages}
        rowKey={(s) => s.id}
        empty={<p className={styles['empty']}>{t('settings.stages.empty')}</p>}
        rowActions={(s) => (
          <OrderedRowMenu
            name={s.name}
            index={ids.indexOf(s.id)}
            count={ids.length}
            first={{
              label: t('settings.edit'),
              onSelect: () => {
                stage.show(s);
              },
            }}
            last={{
              label: t('settings.delete'),
              onSelect: () => {
                remove.show(s);
              },
            }}
            onMove={(delta) => {
              reorder.mutate({
                body: { pipelineId: pipeline.id, stageIds: moved(ids, ids.indexOf(s.id), delta) },
                version: pipeline.version,
              });
            }}
          />
        )}
      />
      <RenameDialog
        key={`rename-${String(rename.session)}`}
        path="/v1/commands/pipeline.update"
        changes={changes}
        version={pipeline.version}
        open={rename.open}
        onOpenChange={rename.setOpen}
        title={t('settings.pipelines.renameTitle', { name: pipeline.name })}
        label={t('settings.pipelines.name')}
        current={pipeline.name}
        body={(name) => ({ pipelineId: pipeline.id, name })}
      />
      <ArchiveConfirm
        key={`archive-${String(archive.session)}`}
        path="/v1/commands/pipeline.archive"
        changes={changes}
        version={pipeline.version}
        open={archive.open}
        onOpenChange={archive.setOpen}
        title={t('settings.pipelines.archiveTitle', { name: pipeline.name })}
        description={t('settings.pipelines.archiveText')}
        confirmLabel={t('settings.archive')}
        done={t('settings.archivedToast', { name: pipeline.name })}
        body={{ pipelineId: pipeline.id }}
      />
      <StageDialog
        key={`stage-${String(stage.session)}`}
        pipeline={pipeline}
        stage={stage.target}
        open={stage.open}
        onOpenChange={stage.setOpen}
      />
      <DeleteStage
        key={`delete-${String(remove.session)}`}
        pipeline={pipeline}
        stage={remove.target}
        open={remove.open}
        onOpenChange={remove.setOpen}
      />
    </Card>
  );
}

/** A new pipeline of the line: its name, and a template (or none, with a motion type). */
function PipelineDialog({
  open,
  onOpenChange,
  line,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  line: Schemas['BusinessLine'];
}) {
  const { t } = useTranslation('shell');
  const labels = useSettingsLabels();
  const errors = useSettingsErrors();
  const toast = useToast();
  const create = useCommand('/v1/commands/pipeline.create', changes);
  const [name, setName] = useState('');
  const [template, setTemplate] = useState<Template>('generic');
  const [motion, setMotion] = useState<MotionType | ''>('');
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('settings.pipelines.newTitle', { line: line.name })}
      submitLabel={t('settings.pipelines.create')}
      busy={create.isPending}
      error={create.error}
      errors={errors}
      onSubmit={() => {
        create.mutate(
          {
            body: {
              businessLineId: line.id,
              name: name.trim(),
              template,
              ...(template === 'empty' && motion !== '' && { motionType: motion }),
            },
          },
          {
            onSuccess: () => {
              toast.success(t('settings.pipelines.created', { name: name.trim() }));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <FormField label={t('settings.pipelines.name')}>
        <TextInput
          required
          maxLength={100}
          value={name}
          onChange={(e) => {
            setName(e.target.value);
          }}
        />
      </FormField>
      <RadioGroup
        label={t('settings.pipelines.template')}
        value={template}
        onValueChange={(v) => {
          setTemplate(v as Template);
        }}
        options={TEMPLATES.map((tpl) => ({ value: tpl, label: labels.template(tpl) }))}
      />
      {template === 'empty' ? (
        <FormField label={t('settings.pipelines.motion')} hint={t('settings.pipelines.motionHint')}>
          <Select
            required
            value={motion}
            placeholder={t('settings.pipelines.motionChoose')}
            options={MOTION_TYPES.map((m) => ({ value: m, label: labels.motion(m) }))}
            onValueChange={(m) => {
              setMotion(m as MotionType);
            }}
          />
        </FormField>
      ) : null}
    </FormDialog>
  );
}

/** A stage's win probability, in percent (R-3.2.6). */
export const PROBABILITY = { min: 0, max: 100 } as const;
/** A stage's rotting threshold in days when it has one; empty is never (R-3.2.6). */
export const ROTTING_DAYS = { min: 1, max: 365 } as const;

/** A whole number from `min` to `max`, or null when the text is not one. */
export function wholeNumber(text: string, min: number, max: number): number | null {
  const trimmed = text.trim();
  if (!/^\d{1,4}$/.test(trimmed)) return null;
  const n = Number(trimmed);
  return n >= min && n <= max ? n : null;
}

/** A new stage at the end of the pipeline, or a change to one: name, win probability, rotting days. */
function StageDialog({
  pipeline,
  stage,
  open,
  onOpenChange,
}: {
  pipeline: Pipeline;
  stage: Stage | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('shell');
  const errors = useSettingsErrors();
  const toast = useToast();
  const create = useCommand('/v1/commands/stage.create', changes);
  const update = useCommand('/v1/commands/stage.update', changes);
  const [name, setName] = useState(stage?.name ?? '');
  const [probability, setProbability] = useState(stage === null ? '' : String(stage.winProbability));
  const [rotting, setRotting] = useState(
    stage === null || stage.rottingDays === 0 ? '' : String(stage.rottingDays),
  );
  const [checked, setChecked] = useState(false);
  const p = wholeNumber(probability, PROBABILITY.min, PROBABILITY.max);
  // Empty is "never" (0 in the API); otherwise ROTTING_DAYS (R-3.2.6).
  const r = rotting.trim() === '' ? 0 : wholeNumber(rotting, ROTTING_DAYS.min, ROTTING_DAYS.max);
  const done = () => {
    toast.success(t('settings.saved'));
    onOpenChange(false);
  };
  const submit = () => {
    setChecked(true);
    if (p === null || r === null) return;
    const trimmed = name.trim();
    if (stage === null) {
      create.mutate(
        {
          body: { pipelineId: pipeline.id, name: trimmed, winProbability: p, rottingDays: r },
          version: pipeline.version,
        },
        { onSuccess: done },
      );
      return;
    }
    const changed = {
      ...(trimmed !== stage.name && { name: trimmed }),
      ...(p !== stage.winProbability && { winProbability: p }),
      ...(r !== stage.rottingDays && { rottingDays: r }),
    };
    if (Object.keys(changed).length === 0) {
      onOpenChange(false);
      return;
    }
    update.mutate({ body: { stageId: stage.id, ...changed }, version: stage.version }, { onSuccess: done });
  };
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={
        stage === null
          ? t('settings.stages.newTitle', { pipeline: pipeline.name })
          : t('settings.stages.editTitle', { name: stage.name })
      }
      submitLabel={stage === null ? t('settings.stages.create') : t('common:save')}
      busy={create.isPending || update.isPending}
      error={create.error ?? update.error}
      errors={errors}
      onSubmit={submit}
    >
      <FormField label={t('settings.stages.name')}>
        <TextInput
          required
          maxLength={100}
          value={name}
          onChange={(e) => {
            setName(e.target.value);
          }}
        />
      </FormField>
      <FormField
        label={t('settings.stages.probability')}
        hint={t('settings.stages.probabilityHint', PROBABILITY)}
        error={checked && p === null ? t('settings.stages.probabilityInvalid', PROBABILITY) : undefined}
      >
        <TextInput
          inputMode="numeric"
          required
          value={probability}
          onChange={(e) => {
            setProbability(e.target.value);
          }}
        />
      </FormField>
      <FormField
        label={t('settings.stages.rotting')}
        hint={t('settings.stages.rottingHint', ROTTING_DAYS)}
        error={checked && r === null ? t('settings.stages.rottingInvalid', ROTTING_DAYS) : undefined}
      >
        <TextInput
          inputMode="numeric"
          value={rotting}
          onChange={(e) => {
            setRotting(e.target.value);
          }}
        />
      </FormField>
    </FormDialog>
  );
}

/**
 * Deletes a stage after asking. A stage that holds deals is refused (`409 stage_has_deals`); the
 * confirmation then asks which stage of the pipeline its deals move to, and deletes with that.
 */
function DeleteStage({
  pipeline,
  stage,
  open,
  onOpenChange,
}: {
  pipeline: Pipeline;
  stage: Stage | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('shell');
  const errors = useSettingsErrors();
  const toast = useToast();
  const remove = useCommand('/v1/commands/stage.delete', changes);
  const [moveTo, setMoveTo] = useState('');
  const [hasDeals, setHasDeals] = useState(false);
  if (stage === null) return null;
  const others = pipeline.stages.filter((s) => s.id !== stage.id);
  return (
    <Confirm
      open={open}
      onOpenChange={onOpenChange}
      title={t('settings.stages.deleteTitle', { name: stage.name })}
      description={t('settings.stages.deleteText')}
      confirmLabel={t('settings.stages.deleteAction')}
      onConfirm={() =>
        remove
          .mutateAsync({
            body: { stageId: stage.id, ...(hasDeals && moveTo !== '' && { moveDealsTo: moveTo }) },
            version: stage.version,
          })
          .then(
            () => {
              toast.success(t('settings.stages.deleted', { name: stage.name }));
            },
            (e: unknown) => {
              if (e instanceof ApiError && e.code === 'stage_has_deals') setHasDeals(true);
              throw e;
            },
          )
      }
    >
      {remove.isError && !(hasDeals && moveTo !== '') ? (
        <ErrorMessage error={remove.error} messages={errors} />
      ) : null}
      {hasDeals ? (
        <FormField label={t('settings.stages.moveDealsTo')}>
          <Select
            value={moveTo}
            placeholder={t('settings.stages.moveDealsChoose')}
            options={others.map((s) => ({ value: s.id, label: s.name }))}
            onValueChange={setMoveTo}
          />
        </FormField>
      ) : null}
    </Confirm>
  );
}
