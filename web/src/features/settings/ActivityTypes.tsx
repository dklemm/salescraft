import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { catalogueKeys, useActivityTypes, useAllActivityTypes, useCommand } from '../../api/catalogue';
import type { Schemas } from '../../api/client';
import { Badge, Button } from '../../ui/base';
import { Table, type Column } from '../../ui/data';
import { useToast } from '../../ui/overlay';
import { ErrorMessage } from '../../ui/messages';
import { useSettingsErrors } from './labels';
import { useTypeName } from '../records/activityTypes';
import { FormDialog, RowMenu, useDialog } from '../records/dialogs';
import { ArchiveConfirm, LabelAndKey, RenameDialog, Section } from './parts';

type ActivityType = Schemas['ActivityType'];

const changes = [catalogueKeys.activityTypes] as const;

/**
 * Activity types (docs/SPEC.md R-3.7.1, R-5.1.8): the five built in (call, meeting, email, task,
 * deadline), which cannot change, then the workspace's own, which can be added, renamed and archived.
 */
export function ActivityTypes() {
  const { t } = useTranslation('shell');
  const types = useActivityTypes();
  // Every type's key stays taken, archived ones' too (R-3.7.1): a new type's key avoids them all.
  const everyType = useAllActivityTypes();
  const create = useDialog<null>();
  const rename = useDialog<ActivityType>();
  const archive = useDialog<ActivityType>();
  const typeName = useTypeName();
  const name = (type: ActivityType) => (type.builtIn ? typeName(type.key) : (type.label ?? type.key));
  const columns: Column<ActivityType>[] = [
    {
      key: 'label',
      header: t('settings.activityTypes.label'),
      cell: (type) => (
        <>
          {name(type)} {type.builtIn ? <Badge>{t('settings.activityTypes.builtIn')}</Badge> : null}
        </>
      ),
    },
    { key: 'key', header: t('settings.key'), cell: (type) => <code>{type.key}</code> },
  ];
  return (
    <Section
      id="settings-activity-types"
      title={t('settings.activityTypes.title')}
      description={t('settings.activityTypes.description')}
      action={
        <Button
          variant="primary"
          onClick={() => {
            create.show(null);
          }}
        >
          {t('settings.activityTypes.new')}
        </Button>
      }
    >
      {types.isError ? <ErrorMessage error={types.error} /> : null}
      <Table
        caption={t('settings.activityTypes.title')}
        columns={columns}
        rows={types.data ?? []}
        rowKey={(type) => type.id ?? type.key}
        loading={types.isPending}
        rowActions={(type) =>
          type.builtIn ? null : (
            <RowMenu
              name={name(type)}
              actions={[
                {
                  label: t('settings.rename'),
                  onSelect: () => {
                    rename.show(type);
                  },
                },
                {
                  label: t('settings.archive'),
                  onSelect: () => {
                    archive.show(type);
                  },
                },
              ]}
            />
          )
        }
      />
      <NewType
        key={create.session}
        open={create.open}
        onOpenChange={create.setOpen}
        taken={(everyType.data ?? types.data ?? []).map((type) => type.key)}
      />
      {rename.target ? (
        <RenameDialog
          key={`rename-${String(rename.session)}`}
          path="/v1/commands/activity_type.update"
          changes={changes}
          version={rename.target.version ?? 0}
          open={rename.open}
          onOpenChange={rename.setOpen}
          title={t('settings.activityTypes.renameTitle', { name: name(rename.target) })}
          label={t('settings.activityTypes.label')}
          current={name(rename.target)}
          body={(label) => ({ activityTypeId: rename.target?.id ?? '', label })}
        />
      ) : null}
      {archive.target ? (
        <ArchiveConfirm
          key={`archive-${String(archive.session)}`}
          path="/v1/commands/activity_type.archive"
          changes={changes}
          version={archive.target.version ?? 0}
          open={archive.open}
          onOpenChange={archive.setOpen}
          title={t('settings.activityTypes.archiveTitle', { name: name(archive.target) })}
          description={t('settings.activityTypes.archiveText')}
          confirmLabel={t('settings.archive')}
          done={t('settings.archivedToast', { name: name(archive.target) })}
          body={{ activityTypeId: archive.target.id ?? '' }}
        />
      ) : null}
    </Section>
  );
}

/** A new activity type: a label, and the stable key activities name it by (made from the label). */
function NewType({
  open,
  onOpenChange,
  taken,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  taken: readonly string[];
}) {
  const { t } = useTranslation('shell');
  const errors = useSettingsErrors();
  const toast = useToast();
  const create = useCommand('/v1/commands/activity_type.create', changes);
  const [entry, setEntry] = useState({ label: '', key: '' });
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('settings.activityTypes.newTitle')}
      submitLabel={t('settings.activityTypes.create')}
      busy={create.isPending}
      error={create.error}
      errors={errors}
      onSubmit={() => {
        create.mutate(
          { body: { label: entry.label.trim(), key: entry.key } },
          {
            onSuccess: (type) => {
              toast.success(t('settings.activityTypes.created', { name: type.label ?? type.key }));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <LabelAndKey
        label={t('settings.activityTypes.label')}
        value={entry}
        taken={taken}
        prefix="type"
        onChange={setEntry}
      />
    </FormDialog>
  );
}
