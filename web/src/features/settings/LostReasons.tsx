import { useTranslation } from 'react-i18next';

import { catalogueKeys, useCommand, useLostReasons } from '../../api/catalogue';
import type { Schemas } from '../../api/client';
import { Button } from '../../ui/base';
import { EmptyState, Table, type Column } from '../../ui/data';
import { useToast } from '../../ui/overlay';
import { ErrorMessage } from '../../ui/messages';
import { useSettingsErrors } from './labels';
import { useDialog } from '../records/dialogs';
import { ArchiveConfirm, moved, NameDialog, OrderedRowMenu, RenameDialog, Section } from './parts';

type Reason = Schemas['LostReason'];

const changes = [catalogueKeys.lostReasons] as const;

/**
 * Lost reasons (docs/SPEC.md R-3.2.7, R-5.1.8): the workspace's list a lost deal names one of, in
 * order; a new reason at the end, relabelling, moving up or down, archiving after asking.
 */
export function LostReasons() {
  const { t } = useTranslation('shell');
  const errors = useSettingsErrors();
  const reasons = useLostReasons();
  const reorder = useCommand('/v1/commands/lost_reason.reorder', changes);
  const create = useDialog<null>();
  const rename = useDialog<Reason>();
  const archive = useDialog<Reason>();
  const ids = (reasons.data ?? []).map((r) => r.id);
  const columns: Column<Reason>[] = [
    { key: 'label', header: t('settings.lostReasons.label'), cell: (r) => r.label },
  ];
  const newButton = (
    <Button
      variant="primary"
      onClick={() => {
        create.show(null);
      }}
    >
      {t('settings.lostReasons.new')}
    </Button>
  );
  return (
    <Section
      id="settings-lost-reasons"
      title={t('settings.lostReasons.title')}
      description={t('settings.lostReasons.description')}
      action={newButton}
    >
      {reasons.isError ? <ErrorMessage error={reasons.error} /> : null}
      {reorder.isError ? <ErrorMessage error={reorder.error} messages={errors} /> : null}
      <Table
        caption={t('settings.lostReasons.title')}
        columns={columns}
        rows={reasons.data ?? []}
        rowKey={(r) => r.id}
        loading={reasons.isPending}
        empty={
          <EmptyState
            headingLevel={3}
            title={t('settings.lostReasons.emptyTitle')}
            description={t('settings.lostReasons.emptyText')}
            action={newButton}
          />
        }
        rowActions={(r) => (
          <OrderedRowMenu
            name={r.label}
            index={ids.indexOf(r.id)}
            count={ids.length}
            first={{
              label: t('settings.rename'),
              onSelect: () => {
                rename.show(r);
              },
            }}
            last={{
              label: t('settings.archive'),
              onSelect: () => {
                archive.show(r);
              },
            }}
            onMove={(delta) => {
              reorder.mutate({ body: { lostReasonIds: moved(ids, ids.indexOf(r.id), delta) } });
            }}
          />
        )}
      />
      <NewReason key={create.session} open={create.open} onOpenChange={create.setOpen} />
      {rename.target ? (
        <RenameDialog
          key={`rename-${String(rename.session)}`}
          path="/v1/commands/lost_reason.update"
          changes={changes}
          version={rename.target.version}
          open={rename.open}
          onOpenChange={rename.setOpen}
          title={t('settings.lostReasons.renameTitle', { name: rename.target.label })}
          label={t('settings.lostReasons.label')}
          current={rename.target.label}
          body={(label) => ({ lostReasonId: rename.target?.id ?? '', label })}
        />
      ) : null}
      {archive.target ? (
        <ArchiveConfirm
          key={`archive-${String(archive.session)}`}
          path="/v1/commands/lost_reason.archive"
          changes={changes}
          version={archive.target.version}
          open={archive.open}
          onOpenChange={archive.setOpen}
          title={t('settings.lostReasons.archiveTitle', { name: archive.target.label })}
          description={t('settings.lostReasons.archiveText')}
          confirmLabel={t('settings.archive')}
          done={t('settings.archivedToast', { name: archive.target.label })}
          body={{ lostReasonId: archive.target.id }}
        />
      ) : null}
    </Section>
  );
}

function NewReason({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const { t } = useTranslation('shell');
  const errors = useSettingsErrors();
  const toast = useToast();
  const create = useCommand('/v1/commands/lost_reason.create', changes);
  return (
    <NameDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('settings.lostReasons.newTitle')}
      label={t('settings.lostReasons.label')}
      initial=""
      submitLabel={t('settings.lostReasons.create')}
      busy={create.isPending}
      error={create.error}
      errors={errors}
      onSave={(label) => {
        create.mutate(
          { body: { label } },
          {
            onSuccess: (r) => {
              toast.success(t('settings.lostReasons.created', { name: r.label }));
              onOpenChange(false);
            },
          },
        );
      }}
    />
  );
}
