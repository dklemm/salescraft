import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import {
  catalogueKeys,
  useAllCustomFields,
  useCommand,
  useCustomFields,
  type EntityType,
  type FieldType,
} from '../../api/catalogue';
import type { Schemas } from '../../api/client';
import { useAllBusinessLines } from '../../api/queries';
import { useSearchParams } from '../../app/router';
import { Badge, Button, Checkbox, FormField, Select, TextInput } from '../../ui/base';
import { EmptyState, Tab, TabList, TabPanel, Tabs, Table, type Column } from '../../ui/data';
import { useToast } from '../../ui/overlay';
import { ErrorMessage } from '../../ui/messages';
import {
  ENTITY_TYPES,
  FIELD_TYPES,
  isSelectType,
  LINE_ENTITY_TYPES,
  useSettingsErrors,
  useSettingsLabels,
} from './labels';
import { FormDialog, LineName, useDialog } from '../records/dialogs';
import { ArchiveConfirm, keyFrom, LabelAndKey, moved, OrderedRowMenu, Section } from './parts';
import styles from './Settings.module.css';

type Field = Schemas['CustomField'];
type Option = Schemas['Option'];

const changes = [catalogueKeys.customFields] as const;

/** The Select value for "the whole workspace": line ids are UUIDs, never this. */
const WORKSPACE = 'workspace';

/** Whether two fields share a scope: the same entity type, and the workspace or the same line. */
const sameScope = (a: Field, b: Field) =>
  a.entityType === b.entityType && a.businessLineId === b.businessLineId;

/**
 * Custom fields (docs/SPEC.md §3.8, R-5.1.8), one tab per entity type (kept in the address as
 * `?entity=`): each field with its key, type, scope (the workspace or one line) and whether it is
 * required; a new field, changing its label, options and whether it is required (never its key or
 * type), moving it within its scope, archiving it after asking.
 */
export function CustomFields() {
  const { t } = useTranslation('shell');
  const labels = useSettingsLabels();
  const [params, setParams] = useSearchParams();
  const asked = params.get('entity');
  const entity = ENTITY_TYPES.find((e) => e === asked) ?? 'person';
  const fields = useCustomFields();
  // Every field's key stays taken, archived ones' too (R-3.8.2): a new field's key avoids them all.
  const everyField = useAllCustomFields();
  // Archived lines too, to name the line of a field scoped to one; new fields go in lines in use.
  const lines = useAllBusinessLines();
  const known = lines.data ?? [];
  const inUse = known.filter((l) => l.archivedAt === undefined);
  const create = useDialog<null>();
  return (
    <Section
      id="settings-fields"
      title={t('settings.fields.title')}
      description={t('settings.fields.description')}
      action={
        <Button
          variant="primary"
          onClick={() => {
            create.show(null);
          }}
        >
          {t('settings.fields.new')}
        </Button>
      }
    >
      {fields.isError ? <ErrorMessage error={fields.error} /> : null}
      <Tabs
        value={entity}
        onValueChange={(value) => {
          setParams({ entity: value });
        }}
      >
        <TabList label={t('settings.fields.entities')}>
          {ENTITY_TYPES.map((e) => (
            <Tab key={e} value={e}>
              {labels.entity(e)}
            </Tab>
          ))}
        </TabList>
        {ENTITY_TYPES.map((e) => (
          <TabPanel key={e} value={e}>
            <FieldTable
              entity={e}
              fields={(fields.data ?? []).filter((f) => f.entityType === e)}
              loading={fields.isPending}
              lines={known}
              onCreate={() => {
                create.show(null);
              }}
            />
          </TabPanel>
        ))}
      </Tabs>
      <FieldDialog
        key={create.session}
        open={create.open}
        onOpenChange={create.setOpen}
        entity={entity}
        field={null}
        lines={inUse}
        taken={(everyField.data ?? fields.data ?? [])
          .filter((f) => f.entityType === entity)
          .map((f) => f.key)}
      />
    </Section>
  );
}

function FieldTable({
  entity,
  fields,
  loading,
  lines,
  onCreate,
}: {
  entity: EntityType;
  fields: readonly Field[];
  loading: boolean;
  /** Every line, archived ones too: a field keeps naming its line. */
  lines: readonly Schemas['BusinessLine'][];
  onCreate: () => void;
}) {
  const { t } = useTranslation('shell');
  const labels = useSettingsLabels();
  const errors = useSettingsErrors();
  const reorder = useCommand('/v1/commands/custom_field.reorder', changes);
  const edit = useDialog<Field>();
  const archive = useDialog<Field>();
  const scopeName = (f: Field) =>
    f.businessLineId === undefined ? (
      t('settings.fields.workspace')
    ) : (
      <LineName line={lines.find((l) => l.id === f.businessLineId)} />
    );
  const columns: Column<Field>[] = [
    {
      key: 'label',
      header: t('settings.fields.label'),
      cell: (f) => (
        <>
          {f.label} {f.required ? <Badge tone="accent">{t('settings.fields.required')}</Badge> : null}
        </>
      ),
    },
    { key: 'key', header: t('settings.key'), cell: (f) => <code>{f.key}</code> },
    { key: 'type', header: t('settings.fields.type'), cell: (f) => labels.fieldType(f.type) },
    { key: 'scope', header: t('settings.fields.scope'), cell: scopeName },
  ];
  const move = (f: Field, delta: -1 | 1) => {
    const scope = fields.filter((x) => sameScope(x, f)).map((x) => x.id);
    reorder.mutate({
      body: {
        entityType: f.entityType,
        ...(f.businessLineId !== undefined && { businessLineId: f.businessLineId }),
        customFieldIds: moved(scope, scope.indexOf(f.id), delta),
      },
    });
  };
  return (
    <>
      {reorder.isError ? <ErrorMessage error={reorder.error} messages={errors} /> : null}
      <Table
        caption={t('settings.fields.caption', { entity: labels.entity(entity) })}
        columns={columns}
        rows={fields}
        rowKey={(f) => f.id}
        loading={loading}
        empty={
          <EmptyState
            headingLevel={3}
            title={t('settings.fields.emptyTitle', { entity: labels.entity(entity) })}
            description={t('settings.fields.emptyText')}
            action={
              <Button variant="primary" onClick={onCreate}>
                {t('settings.fields.new')}
              </Button>
            }
          />
        }
        rowActions={(f) => {
          const scope = fields.filter((x) => sameScope(x, f));
          return (
            <OrderedRowMenu
              name={f.label}
              index={scope.indexOf(f)}
              count={scope.length}
              first={{
                label: t('settings.edit'),
                onSelect: () => {
                  edit.show(f);
                },
              }}
              last={{
                label: t('settings.archive'),
                onSelect: () => {
                  archive.show(f);
                },
              }}
              onMove={(delta) => {
                move(f, delta);
              }}
            />
          );
        }}
      />
      {edit.target ? (
        <FieldDialog
          key={`edit-${String(edit.session)}`}
          open={edit.open}
          onOpenChange={edit.setOpen}
          entity={entity}
          field={edit.target}
          lines={lines.filter((l) => l.archivedAt === undefined)}
          taken={[]}
        />
      ) : null}
      {archive.target ? (
        <ArchiveConfirm
          key={`archive-${String(archive.session)}`}
          path="/v1/commands/custom_field.archive"
          changes={changes}
          version={archive.target.version}
          open={archive.open}
          onOpenChange={archive.setOpen}
          title={t('settings.fields.archiveTitle', { name: archive.target.label })}
          description={t('settings.fields.archiveText')}
          confirmLabel={t('settings.archive')}
          done={t('settings.archivedToast', { name: archive.target.label })}
          body={{ customFieldId: archive.target.id }}
        />
      ) : null}
    </>
  );
}

/** An option being edited: `fresh` ones are new in this dialog (and may still be removed). */
interface DraftOption extends Option {
  fresh: boolean;
  /** Stable while the key follows the label: the row's React key. */
  uid: string;
}

/**
 * A new field of the entity type (label, key, type, scope, required, options), or a change to one
 * (label, required, options; sent with the version read, and only what changed).
 */
function FieldDialog({
  open,
  onOpenChange,
  entity,
  field,
  lines,
  taken,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  entity: EntityType;
  field: Field | null;
  lines: readonly Schemas['BusinessLine'][];
  taken: readonly string[];
}) {
  const { t } = useTranslation('shell');
  const labels = useSettingsLabels();
  const errors = useSettingsErrors();
  const toast = useToast();
  const create = useCommand('/v1/commands/custom_field.create', changes);
  const update = useCommand('/v1/commands/custom_field.update', changes);
  const [entry, setEntry] = useState({ label: field?.label ?? '', key: field?.key ?? '' });
  const [type, setType] = useState<FieldType>(field?.type ?? 'text');
  const [scope, setScope] = useState(field?.businessLineId ?? WORKSPACE);
  const [required, setRequired] = useState(field?.required ?? false);
  const [options, setOptions] = useState<DraftOption[]>(
    (field?.options ?? []).map((o) => ({ ...o, fresh: false, uid: o.key })),
  );
  const selectType = isSelectType(type);
  const sent = options
    .filter((o) => !o.fresh || o.label.trim() !== '')
    .map((o) => ({ key: o.key, label: o.label.trim(), ...(o.archived === true && { archived: true }) }));
  const done = (name: string) => {
    toast.success(t('settings.fields.saved', { name }));
    onOpenChange(false);
  };
  const submit = () => {
    const label = entry.label.trim();
    if (field === null) {
      create.mutate(
        {
          body: {
            entityType: entity,
            key: entry.key,
            label,
            type,
            required,
            ...(scope !== WORKSPACE && { businessLineId: scope }),
            ...(selectType && { options: sent }),
          },
        },
        {
          onSuccess: () => {
            done(label);
          },
        },
      );
      return;
    }
    const optionsChanged =
      JSON.stringify(sent) !==
      JSON.stringify(
        field.options.map((o) => ({
          key: o.key,
          label: o.label,
          ...(o.archived === true && { archived: true }),
        })),
      );
    const changed = {
      ...(label !== field.label && { label }),
      ...(required !== field.required && { required }),
      ...(selectType && optionsChanged && { options: sent }),
    };
    if (Object.keys(changed).length === 0) {
      onOpenChange(false);
      return;
    }
    update.mutate(
      { body: { customFieldId: field.id, ...changed }, version: field.version },
      {
        onSuccess: () => {
          done(label);
        },
      },
    );
  };
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      size="lg"
      title={
        field === null
          ? t('settings.fields.newTitle', { entity: labels.entity(entity) })
          : t('settings.fields.editTitle', { name: field.label })
      }
      description={field === null ? undefined : t('settings.fields.editDescription')}
      submitLabel={field === null ? t('settings.fields.create') : t('common:save')}
      busy={create.isPending || update.isPending}
      error={create.error ?? update.error}
      errors={errors}
      onSubmit={submit}
    >
      {field === null ? (
        <>
          <LabelAndKey
            label={t('settings.fields.label')}
            value={entry}
            taken={taken}
            prefix="field"
            onChange={setEntry}
          />
          <FormField label={t('settings.fields.type')} hint={t('settings.fields.typeHint')}>
            <Select
              value={type}
              options={FIELD_TYPES.map((ft) => ({ value: ft, label: labels.fieldType(ft) }))}
              onValueChange={(v) => {
                setType(v as FieldType);
              }}
            />
          </FormField>
          {LINE_ENTITY_TYPES.includes(entity) ? (
            <FormField label={t('settings.fields.scope')} hint={t('settings.fields.scopeHint')}>
              <Select
                value={scope}
                options={[
                  { value: WORKSPACE, label: t('settings.fields.workspace') },
                  ...lines.map((l) => ({ value: l.id, label: l.name })),
                ]}
                onValueChange={setScope}
              />
            </FormField>
          ) : null}
        </>
      ) : (
        <FormField label={t('settings.fields.label')}>
          <TextInput
            required
            maxLength={100}
            value={entry.label}
            onChange={(e) => {
              setEntry({ ...entry, label: e.target.value });
            }}
          />
        </FormField>
      )}
      <Checkbox
        label={t('settings.fields.requiredLabel')}
        checked={required}
        onCheckedChange={(c) => {
          setRequired(c === true);
        }}
      />
      {selectType ? <OptionsEditor options={options} editing={field !== null} onChange={setOptions} /> : null}
    </FormDialog>
  );
}

/**
 * A select field's options, in order: each label can change; an option the field has is archived
 * rather than removed (records may hold its key, R-3.8.3); a new one gets a key made from its label.
 */
function OptionsEditor({
  options,
  editing,
  onChange,
}: {
  options: readonly DraftOption[];
  editing: boolean;
  onChange: (options: DraftOption[]) => void;
}) {
  const { t } = useTranslation('shell');
  const keys = options.map((o) => o.key);
  const change = (index: number, next: Partial<DraftOption>) => {
    onChange(options.map((o, i) => (i === index ? { ...o, ...next } : o)));
  };
  return (
    <div role="group" aria-labelledby="field-options" className={styles['form']}>
      <h3 id="field-options" className={styles['subheading']}>
        {t('settings.fields.options')}
      </h3>
      <ul className={styles['options']}>
        {options.map((o, i) => (
          <li key={o.uid} className={styles['option']}>
            <FormField label={t('settings.fields.option', { number: i + 1 })}>
              <TextInput
                required={!o.fresh}
                maxLength={100}
                value={o.label}
                onChange={(e) => {
                  const label = e.target.value;
                  const others = keys.filter((k) => k !== o.key);
                  change(i, o.fresh ? { label, key: keyFrom(label, others, 'option') } : { label });
                }}
              />
            </FormField>
            {o.fresh ? (
              <Button
                variant="ghost"
                onClick={() => {
                  onChange(options.filter((_, j) => j !== i));
                }}
              >
                {t('settings.fields.removeOption')}
              </Button>
            ) : (
              <Checkbox
                label={t('settings.fields.archivedOption')}
                checked={o.archived === true}
                onCheckedChange={(c) => {
                  change(i, { archived: c === true });
                }}
              />
            )}
          </li>
        ))}
      </ul>
      <div>
        <Button
          onClick={() => {
            const key = keyFrom(`option ${String(options.length + 1)}`, keys, 'option');
            onChange([
              ...options,
              { key, label: '', fresh: true, uid: `new-${key}-${String(options.length)}` },
            ]);
          }}
        >
          {t('settings.fields.addOption')}
        </Button>
      </div>
      {editing ? <p className={styles['muted']}>{t('settings.fields.optionsHint')}</p> : null}
    </div>
  );
}
