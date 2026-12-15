// The pieces the settings screens share: a section with its heading and action, a form in a dialog,
// a row's actions menu, a dialog with one name, moving a row up or down, and keys made from labels.
import type { QueryKey } from '@tanstack/react-query';
import { useId, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import type { BodyOf, CommandPath, Schemas } from '../../api/client';

import { Badge, Button, FormField, Icon, IconButton, TextInput } from '../../ui/base';
import { Confirm, Dialog, DialogClose, Menu, MenuItem, useToast } from '../../ui/overlay';
import { ErrorMessage, type Messages } from '../../ui/messages';
import { useSettingsErrors } from './labels';
import styles from './Settings.module.css';

/** A settings section: its heading, a sentence about it, its main action, and its content. */
export function Section({
  id,
  title,
  description,
  action,
  children,
}: {
  id: string;
  title: string;
  description: string;
  action?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section aria-labelledby={id} className={styles['section']}>
      <div className={styles['sectionHead']}>
        <div>
          <h2 id={id} className={styles['heading']}>
            {title}
          </h2>
          <p className={styles['description']}>{description}</p>
        </div>
        {action}
      </div>
      {children}
    </section>
  );
}

interface FormDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description?: string | undefined;
  submitLabel: string;
  /** The command is on its way: the dialog stays open and its button busy. */
  busy: boolean;
  /** The command's refusal, said inline; null when there is none. */
  error: unknown;
  errors: Messages;
  onSubmit: () => void;
  children: ReactNode;
  size?: 'sm' | 'md' | 'lg';
}

/**
 * A form in a dialog: Cancel and the submit button in the footer; a refusal said inline above them,
 * the dialog staying open; while the command runs it cannot be closed (its outcome would be hidden).
 */
export function FormDialog({
  open,
  onOpenChange,
  title,
  description,
  submitLabel,
  busy,
  error,
  errors,
  onSubmit,
  children,
  size = 'md',
}: FormDialogProps) {
  const { t } = useTranslation('common');
  const formId = useId();
  return (
    <Dialog
      open={open}
      size={size}
      onOpenChange={(next) => {
        if (!busy) onOpenChange(next);
      }}
      title={title}
      description={description}
      footer={
        <>
          <DialogClose>
            <Button disabled={busy}>{t('cancel')}</Button>
          </DialogClose>
          <Button type="submit" form={formId} variant="primary" loading={busy}>
            {submitLabel}
          </Button>
        </>
      }
    >
      <form
        id={formId}
        className={styles['form']}
        onSubmit={(e) => {
          e.preventDefault();
          onSubmit();
        }}
      >
        {children}
        {error === null || error === undefined ? null : <ErrorMessage error={error} messages={errors} />}
      </form>
    </Dialog>
  );
}

export interface RowAction {
  label: string;
  onSelect: () => void;
  disabled?: boolean;
}

/** A row's actions, in a menu behind a "…" button named after the row. */
export function RowMenu({ name, actions }: { name: string; actions: readonly RowAction[] }) {
  const { t } = useTranslation('shell');
  return (
    <Menu
      align="end"
      trigger={
        <IconButton
          size="sm"
          variant="ghost"
          label={t('settings.actions', { name })}
          icon={<Icon.Ellipsis size={16} />}
        />
      }
    >
      {actions.map((a) => (
        <MenuItem key={a.label} onSelect={a.onSelect} disabled={a.disabled === true}>
          {a.label}
        </MenuItem>
      ))}
    </Menu>
  );
}

/**
 * A business line by its name, with an "Archived" badge when it is archived (R-3.2.1: what it holds
 * keeps its line); a line the reader cannot see is said to be not available.
 */
export function LineName({ line }: { line: Schemas['BusinessLine'] | undefined }) {
  const { t } = useTranslation('shell');
  if (line === undefined) return <>{t('common:records.unknownRecord')}</>;
  return (
    <>
      {line.name}
      {line.archivedAt === undefined ? null : (
        <>
          {' '}
          <Badge tone="warning">{t('settings.archived')}</Badge>
        </>
      )}
    </>
  );
}

/** The ids in the order after moving the one at `index` by `delta` places (clamped at the ends). */
export function moved(ids: readonly string[], index: number, delta: -1 | 1): string[] {
  const next = [...ids];
  const to = Math.min(Math.max(index + delta, 0), ids.length - 1);
  const [id] = next.splice(index, 1);
  if (id !== undefined) next.splice(to, 0, id);
  return next;
}

/** "Move up" and "Move down" for the row at `index` of `count`, each disabled at its end. */
export function useMoveActions(index: number, count: number, move: (delta: -1 | 1) => void): RowAction[] {
  const { t } = useTranslation('shell');
  return [
    {
      label: t('settings.moveUp'),
      disabled: index === 0,
      onSelect: () => {
        move(-1);
      },
    },
    {
      label: t('settings.moveDown'),
      disabled: index === count - 1,
      onSelect: () => {
        move(1);
      },
    },
  ];
}

/**
 * The menu of a row in an ordered list: its first action, "Move up" and "Move down" (each disabled at
 * its end), then its last action (pipelines' stages, lost reasons, custom fields).
 */
export function OrderedRowMenu({
  name,
  index,
  count,
  onMove,
  first,
  last,
}: {
  name: string;
  index: number;
  count: number;
  onMove: (delta: -1 | 1) => void;
  first: RowAction;
  last: RowAction;
}) {
  const moves = useMoveActions(index, count, onMove);
  return <RowMenu name={name} actions={[first, ...moves, last]} />;
}

/** Latin letters that NFKD leaves whole, written as their usual ASCII spelling. */
const SPELLED: Readonly<Record<string, string>> = {
  ß: 'ss',
  æ: 'ae',
  ø: 'oe',
  œ: 'oe',
  ł: 'l',
  đ: 'd',
  ð: 'd',
  þ: 'th',
  ı: 'i',
};

/**
 * A stable key from a label, as the API's keys are written (`^[a-z][a-z0-9_]{0,62}$`): lower-cased,
 * accents dropped, letters without one written out (ß and ẞ as ss, æ as ae, ø as oe, ł as l…), anything
 * else between words as one "_"; a key that would not start with a letter gets `prefix` first; one that
 * is taken gets `_2`, `_3`… The person may change it before saving.
 */
export function keyFrom(label: string, taken: readonly string[] = [], prefix = 'f'): string {
  let key = label
    .toLowerCase()
    .normalize('NFKD')
    .replace(/\p{M}/gu, '')
    .replace(/[ßæøœłđðþı]/g, (c) => SPELLED[c] ?? c)
    .replace(/[^a-z0-9]+/g, '_')
    .replace(/^_+|_+$/g, '');
  if (!/^[a-z]/.test(key)) key = key === '' ? prefix : `${prefix}_${key}`;
  key = key.slice(0, 60).replace(/_+$/, '');
  let candidate = key;
  for (let n = 2; taken.includes(candidate); n += 1) {
    const suffix = `_${String(n)}`;
    candidate = key.slice(0, 63 - suffix.length).replace(/_+$/, '') + suffix;
  }
  return candidate;
}

/**
 * Which record a dialog works on and whether it is open. `session` changes with every opening: the
 * dialog is keyed by it, so each opening starts from the record as it is (and without the last error).
 */
export function useDialog<T>() {
  const [state, setState] = useState<{ open: boolean; target: T | null; session: number }>({
    open: false,
    target: null,
    session: 0,
  });
  return {
    ...state,
    show: (target: T | null) => {
      setState((s) => ({ open: true, target, session: s.session + 1 }));
    },
    setOpen: (open: boolean) => {
      setState((s) => ({ ...s, open }));
    },
  };
}

/** The most characters a name or label has: pipelines, products, lost reasons (docs/SPEC.md §4), activity types (R-3.7.1). */
export const NAME_MAX = 100;

/**
 * A dialog that asks for one name: create or rename a product, a pipeline, a lost reason, an activity
 * type. Key it by the opening (useDialog's `session`).
 */
export function NameDialog({
  open,
  onOpenChange,
  title,
  label,
  initial,
  submitLabel,
  busy,
  error,
  errors,
  onSave,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  label: string;
  initial: string;
  submitLabel: string;
  busy: boolean;
  error: unknown;
  errors: Messages;
  onSave: (name: string) => void;
}) {
  const [name, setName] = useState(initial);
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={title}
      submitLabel={submitLabel}
      busy={busy}
      error={error}
      errors={errors}
      size="sm"
      onSubmit={() => {
        onSave(name.trim());
      }}
    >
      <FormField label={label}>
        <TextInput
          required
          maxLength={NAME_MAX}
          value={name}
          onChange={(e) => {
            setName(e.target.value);
          }}
        />
      </FormField>
    </FormDialog>
  );
}

interface CommandDialogProps<P extends CommandPath> {
  /** The command, and the answers it changes. */
  path: P;
  changes: readonly QueryKey[];
  /** The version of the record as the screen read it (If-Match). */
  version: number;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
}

/**
 * Renames a record with one command (`product.update`, `pipeline.update`, `lost_reason.update`,
 * `activity_type.update`): nothing is sent when the name is unchanged; a saved name closes the dialog
 * with a toast, a refusal stays inline.
 */
export function RenameDialog<P extends CommandPath>({
  path,
  changes,
  version,
  open,
  onOpenChange,
  title,
  label,
  current,
  body,
}: CommandDialogProps<P> & { label: string; current: string; body: (name: string) => BodyOf<P> }) {
  const { t } = useTranslation('shell');
  const errors = useSettingsErrors();
  const toast = useToast();
  const update = useCommand(path, changes);
  return (
    <NameDialog
      open={open}
      onOpenChange={onOpenChange}
      title={title}
      label={label}
      initial={current}
      submitLabel={t('common:save')}
      busy={update.isPending}
      error={update.error}
      errors={errors}
      onSave={(name) => {
        if (name === current) {
          onOpenChange(false);
          return;
        }
        update.mutate(
          { body: body(name), version },
          {
            onSuccess: () => {
              toast.success(t('settings.saved'));
              onOpenChange(false);
            },
          },
        );
      }}
    />
  );
}

/**
 * Archives a record with one command after asking; the confirmation names it and says what follows.
 * Archived, it is confirmed in a toast; a refusal is said in the confirmation, which stays open.
 */
export function ArchiveConfirm<P extends CommandPath>({
  path,
  changes,
  version,
  open,
  onOpenChange,
  title,
  description,
  confirmLabel,
  done,
  body,
}: CommandDialogProps<P> & { description: string; confirmLabel: string; done: string; body: BodyOf<P> }) {
  const errors = useSettingsErrors();
  const toast = useToast();
  const archive = useCommand(path, changes);
  return (
    <Confirm
      open={open}
      onOpenChange={onOpenChange}
      title={title}
      description={description}
      confirmLabel={confirmLabel}
      onConfirm={() =>
        archive.mutateAsync({ body, version }).then(() => {
          toast.success(done);
        })
      }
    >
      {archive.isError ? <ErrorMessage error={archive.error} messages={errors} /> : null}
    </Confirm>
  );
}

/**
 * A label and the stable key made from it (keyFrom) until the person edits the key; the key never
 * changes once saved, which its hint says.
 */
export function LabelAndKey({
  label,
  value,
  taken,
  prefix,
  onChange,
}: {
  label: string;
  value: { label: string; key: string };
  taken: readonly string[];
  prefix: string;
  onChange: (value: { label: string; key: string }) => void;
}) {
  const { t } = useTranslation('shell');
  const [edited, setEdited] = useState(false);
  return (
    <>
      <FormField label={label}>
        <TextInput
          required
          maxLength={100}
          value={value.label}
          onChange={(e) => {
            const next = e.target.value;
            onChange({ label: next, key: edited ? value.key : keyFrom(next, taken, prefix) });
          }}
        />
      </FormField>
      <FormField label={t('settings.key')} hint={t('settings.keyHint')}>
        <TextInput
          required
          maxLength={63}
          pattern="[a-z][a-z0-9_]{0,62}"
          className={styles['key']}
          value={value.key}
          onChange={(e) => {
            setEdited(true);
            onChange({ label: value.label, key: e.target.value });
          }}
        />
      </FormField>
    </>
  );
}
