import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { catalogueKeys, useCommand, useProducts } from '../../api/catalogue';
import type { Schemas } from '../../api/client';
import { useAllBusinessLines } from '../../api/queries';
import { Button, FormField, Select, TextInput } from '../../ui/base';
import { EmptyState, Table, type Column } from '../../ui/data';
import { useToast } from '../../ui/overlay';
import { ErrorMessage } from '../../ui/messages';
import { useSettingsErrors } from './labels';
import { FormDialog, LineName, RowMenu, useDialog } from '../records/dialogs';
import { ArchiveConfirm, RenameDialog, Section } from './parts';

type Product = Schemas['Product'];

const changes = [catalogueKeys.products] as const;

/**
 * Products (docs/SPEC.md R-3.2.3, R-5.1.8): what the lines sell, each in one line; a new product,
 * renaming one, archiving one after asking. Products of lines the reader may see.
 */
export function Products() {
  const { t } = useTranslation('shell');
  const products = useProducts();
  // Archived lines too, to name the line of a product that is in one (R-3.2.1); new ones go in lines in use.
  const lines = useAllBusinessLines();
  const known = lines.data ?? [];
  const inUse = known.filter((l) => l.archivedAt === undefined);
  const lineName = (id: string) => <LineName line={known.find((l) => l.id === id)} variant="badge" />;
  const create = useDialog<null>();
  const rename = useDialog<Product>();
  const archive = useDialog<Product>();
  const columns: Column<Product>[] = [
    { key: 'name', header: t('settings.products.name'), cell: (p) => p.name },
    { key: 'line', header: t('settings.products.line'), cell: (p) => lineName(p.businessLineId) },
  ];
  const newButton = (
    <Button
      variant="primary"
      disabled={inUse.length === 0}
      onClick={() => {
        create.show(null);
      }}
    >
      {t('settings.products.new')}
    </Button>
  );
  return (
    <Section
      id="settings-products"
      title={t('settings.products.title')}
      description={t('settings.products.description')}
      action={newButton}
    >
      {products.isError ? <ErrorMessage error={products.error} /> : null}
      <Table
        caption={t('settings.products.title')}
        columns={columns}
        rows={products.data ?? []}
        rowKey={(p) => p.id}
        loading={products.isPending}
        empty={
          <EmptyState
            headingLevel={3}
            title={t('settings.products.emptyTitle')}
            description={t('settings.products.emptyText')}
            action={newButton}
          />
        }
        rowActions={(p) => (
          <RowMenu
            name={p.name}
            actions={[
              {
                label: t('settings.rename'),
                onSelect: () => {
                  rename.show(p);
                },
              },
              {
                label: t('settings.archive'),
                onSelect: () => {
                  archive.show(p);
                },
              },
            ]}
          />
        )}
      />
      <NewProduct key={create.session} open={create.open} onOpenChange={create.setOpen} lines={inUse} />
      {rename.target ? (
        <RenameDialog
          key={`rename-${String(rename.session)}`}
          path="/v1/commands/product.update"
          changes={changes}
          version={rename.target.version}
          open={rename.open}
          onOpenChange={rename.setOpen}
          title={t('settings.products.renameTitle', { name: rename.target.name })}
          label={t('settings.products.name')}
          current={rename.target.name}
          body={(name) => ({ productId: rename.target?.id ?? '', name })}
        />
      ) : null}
      {archive.target ? (
        <ArchiveConfirm
          key={`archive-${String(archive.session)}`}
          path="/v1/commands/product.archive"
          changes={changes}
          version={archive.target.version}
          open={archive.open}
          onOpenChange={archive.setOpen}
          title={t('settings.products.archiveTitle', { name: archive.target.name })}
          description={t('settings.products.archiveText')}
          confirmLabel={t('settings.archive')}
          done={t('settings.archivedToast', { name: archive.target.name })}
          body={{ productId: archive.target.id }}
        />
      ) : null}
    </Section>
  );
}

function NewProduct({
  open,
  onOpenChange,
  lines,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  lines: readonly Schemas['BusinessLine'][];
}) {
  const { t } = useTranslation('shell');
  const errors = useSettingsErrors();
  const toast = useToast();
  const create = useCommand('/v1/commands/product.create', changes);
  const [name, setName] = useState('');
  const [line, setLine] = useState(lines.length === 1 ? (lines[0]?.id ?? '') : '');
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('settings.products.newTitle')}
      submitLabel={t('settings.products.create')}
      busy={create.isPending}
      error={create.error}
      errors={errors}
      onSubmit={() => {
        if (line === '') return;
        create.mutate(
          { body: { businessLineId: line, name: name.trim() } },
          {
            onSuccess: (p) => {
              toast.success(t('settings.products.created', { name: p.name }));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <FormField label={t('settings.products.line')}>
        <Select
          required
          value={line}
          placeholder={t('settings.products.lineChoose')}
          options={lines.map((l) => ({ value: l.id, label: l.name }))}
          onValueChange={setLine}
        />
      </FormField>
      <FormField label={t('settings.products.name')}>
        <TextInput
          required
          maxLength={100}
          value={name}
          onChange={(e) => {
            setName(e.target.value);
          }}
        />
      </FormField>
    </FormDialog>
  );
}
