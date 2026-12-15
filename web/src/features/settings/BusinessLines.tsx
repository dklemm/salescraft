import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { lineChanges, useCommand, useCurrencies, type LineColour } from '../../api/catalogue';
import type { Schemas } from '../../api/client';
import { useAllBusinessLines } from '../../api/queries';
import { useLocale } from '../../i18n/useLocale';
import { Badge, Button, FormField, LineBadge, RadioGroup, Select, TextInput } from '../../ui/base';
import { EmptyState, Table, type Column } from '../../ui/data';
import { useToast } from '../../ui/overlay';
import { ErrorMessage } from '../../ui/messages';
import { currencyName } from '../records/money';
import { LINE_COLOURS, TEMPLATES, useSettingsErrors, useSettingsLabels, type Template } from './labels';
import { FormDialog, RowMenu, useDialog } from '../records/dialogs';
import { ArchiveConfirm, Section } from './parts';

type Line = Schemas['BusinessLine'];

/**
 * Business lines (docs/SPEC.md R-3.2.1, R-3.2.2, R-5.1.8): every line with its colour and default
 * currency, archived ones marked; a new line with its first pipeline from a template in the same
 * step; changing, archiving (after asking) and restoring a line.
 */
export function BusinessLines() {
  const { t } = useTranslation('shell');
  const labels = useSettingsLabels();
  const toast = useToast();
  const lines = useAllBusinessLines();
  const dialog = useDialog<Line>();
  const archive = useDialog<Line>();
  const restore = useCommand('/v1/commands/business_line.restore', lineChanges);
  const columns: Column<Line>[] = [
    {
      key: 'name',
      header: t('settings.lines.name'),
      cell: (l) => (
        <>
          {l.name}{' '}
          {l.archivedAt === undefined ? null : <Badge tone="warning">{t('settings.archived')}</Badge>}
        </>
      ),
    },
    {
      key: 'colour',
      header: t('settings.lines.colour'),
      cell: (l) => (
        <LineBadge colour={l.colour} variant="inline">
          {labels.colour(l.colour)}
        </LineBadge>
      ),
    },
    { key: 'currency', header: t('settings.lines.currency'), cell: (l) => l.defaultCurrency },
  ];
  return (
    <Section
      id="settings-lines"
      title={t('settings.lines.title')}
      description={t('settings.lines.description')}
      action={
        <Button
          variant="primary"
          onClick={() => {
            dialog.show(null);
          }}
        >
          {t('settings.lines.new')}
        </Button>
      }
    >
      {lines.isError ? <ErrorMessage error={lines.error} /> : null}
      {restore.isError ? <ErrorMessage error={restore.error} /> : null}
      <Table
        caption={t('settings.lines.title')}
        columns={columns}
        rows={lines.data ?? []}
        rowKey={(l) => l.id}
        loading={lines.isPending}
        empty={
          <EmptyLines
            onCreate={() => {
              dialog.show(null);
            }}
          />
        }
        rowActions={(l) => (
          <RowMenu
            name={l.name}
            actions={
              l.archivedAt === undefined
                ? [
                    {
                      label: t('settings.edit'),
                      onSelect: () => {
                        dialog.show(l);
                      },
                    },
                    {
                      label: t('settings.archive'),
                      onSelect: () => {
                        archive.show(l);
                      },
                    },
                  ]
                : [
                    {
                      label: t('settings.restore'),
                      onSelect: () => {
                        restore.mutate(
                          { body: { businessLineId: l.id }, version: l.version },
                          {
                            onSuccess: () => {
                              toast.success(t('settings.lines.restored', { name: l.name }));
                            },
                          },
                        );
                      },
                    },
                  ]
            }
          />
        )}
      />
      <LineDialog
        key={dialog.session}
        open={dialog.open}
        onOpenChange={dialog.setOpen}
        line={dialog.target}
        taken={(lines.data ?? []).filter((l) => l.archivedAt === undefined).map((l) => l.colour)}
      />
      {archive.target ? (
        <ArchiveConfirm
          key={`archive-${String(archive.session)}`}
          path="/v1/commands/business_line.archive"
          changes={lineChanges}
          version={archive.target.version}
          open={archive.open}
          onOpenChange={archive.setOpen}
          title={t('settings.lines.archiveTitle', { name: archive.target.name })}
          description={t('settings.lines.archiveText')}
          confirmLabel={t('settings.archive')}
          done={t('settings.archivedToast', { name: archive.target.name })}
          body={{ businessLineId: archive.target.id }}
        />
      ) : null}
    </Section>
  );
}

/** No line yet: the first step of a new workspace, with its button (docs/proposals/crm-core.md §3.5). */
function EmptyLines({ onCreate }: { onCreate: () => void }) {
  const { t } = useTranslation('shell');
  return (
    <EmptyState
      headingLevel={3}
      title={t('settings.lines.emptyTitle')}
      description={t('settings.lines.emptyText')}
      action={
        <Button variant="primary" onClick={onCreate}>
          {t('settings.lines.new')}
        </Button>
      }
    />
  );
}

/**
 * A new line (name, colour, default currency, the template of its first pipeline) or a change to one
 * (name, colour, currency; sent with the version read, and only what changed).
 */
function LineDialog({
  open,
  onOpenChange,
  line,
  taken,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  line: Line | null;
  taken: readonly LineColour[];
}) {
  const { t } = useTranslation('shell');
  const { locale } = useLocale();
  const labels = useSettingsLabels();
  const errors = useSettingsErrors();
  const toast = useToast();
  const currencies = useCurrencies();
  const create = useCommand('/v1/commands/business_line.create', lineChanges);
  const update = useCommand('/v1/commands/business_line.update', lineChanges);
  const [name, setName] = useState(line?.name ?? '');
  // A new line's colour and currency are the server's choice unless the person makes one (R-3.2.1).
  const [colour, setColour] = useState<LineColour | ''>(line?.colour ?? '');
  const [currency, setCurrency] = useState(line?.defaultCurrency ?? '');
  const [template, setTemplate] = useState<Template>('generic');
  const busy = create.isPending || update.isPending;
  const done = (message: string) => {
    toast.success(message);
    onOpenChange(false);
  };
  const submit = () => {
    const trimmed = name.trim();
    if (line === null) {
      create.mutate(
        {
          body: {
            name: trimmed,
            ...(colour !== '' && { colour }),
            ...(currency !== '' && { defaultCurrency: currency }),
            ...(template !== 'empty' && { pipelineTemplate: template }),
          },
        },
        {
          onSuccess: (created) => {
            done(t('settings.lines.created', { name: created.name }));
          },
        },
      );
      return;
    }
    const changed = {
      ...(trimmed !== line.name && { name: trimmed }),
      ...(colour !== '' && colour !== line.colour && { colour }),
      ...(currency !== '' && currency !== line.defaultCurrency && { defaultCurrency: currency }),
    };
    if (Object.keys(changed).length === 0) {
      onOpenChange(false);
      return;
    }
    update.mutate(
      { body: { businessLineId: line.id, ...changed }, version: line.version },
      {
        onSuccess: () => {
          done(t('settings.lines.saved', { name: trimmed }));
        },
      },
    );
  };
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={
        line === null ? t('settings.lines.newTitle') : t('settings.lines.editTitle', { name: line.name })
      }
      description={line === null ? t('settings.lines.newDescription') : undefined}
      submitLabel={line === null ? t('settings.lines.create') : t('common:save')}
      busy={busy}
      error={create.error ?? update.error}
      errors={errors}
      onSubmit={submit}
    >
      <FormField label={t('settings.lines.name')}>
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
        label={t('settings.lines.colour')}
        hint={line === null ? t('settings.lines.colourHint') : undefined}
      >
        <Select
          value={colour}
          placeholder={t('settings.lines.colourAuto')}
          options={LINE_COLOURS.map((c) => ({
            value: c,
            // The swatch beside the colour's name (R-5.1.12), the colours in use marked (R-5.1.8).
            label: (
              <LineBadge colour={c} variant="inline">
                {taken.includes(c) && c !== line?.colour
                  ? t('settings.lines.colourTaken', { colour: labels.colour(c) })
                  : labels.colour(c)}
              </LineBadge>
            ),
          }))}
          onValueChange={(c) => {
            setColour(c as LineColour);
          }}
        />
      </FormField>
      <FormField label={t('settings.lines.currency')} hint={t('settings.lines.currencyHint')}>
        <Select
          value={currency}
          placeholder={t('settings.lines.currencyAuto')}
          disabled={currencies.isPending}
          options={(currencies.data ?? []).map((c) => ({
            value: c.code,
            label: `${c.code} · ${currencyName(locale, c.code)}`,
          }))}
          onValueChange={setCurrency}
        />
      </FormField>
      {line === null ? (
        <RadioGroup
          label={t('settings.lines.template')}
          value={template}
          onValueChange={(v) => {
            setTemplate(v as Template);
          }}
          options={TEMPLATES.map((tpl) => ({
            value: tpl,
            label: tpl === 'empty' ? t('settings.lines.noPipeline') : labels.template(tpl),
          }))}
        />
      ) : null}
    </FormDialog>
  );
}
