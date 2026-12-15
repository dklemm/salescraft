// The dialog and row pieces every record screen shares (docs/SPEC.md R-5.1.9): a form in a dialog, which
// record a dialog works on, a row's actions menu, and a business line by its name.
import { useId, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import type { Schemas } from '../../api/client';
import { Badge, Button, Icon, IconButton, LineBadge, type LineBadgeVariant } from '../../ui/base';
import { ErrorMessage, type Messages } from '../../ui/messages';
import { Dialog, DialogClose, Menu, MenuItem } from '../../ui/overlay';
import styles from './records.module.css';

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
  const { t } = useTranslation('common');
  return (
    <Menu
      align="end"
      trigger={
        <IconButton
          size="sm"
          variant="ghost"
          label={t('records.actions', { name })}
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
 * A business line by its name with its colour's dot (R-5.1.12; `badge` makes it a pill in the line's
 * colours, for tables), and an "Archived" badge when it is archived (R-3.2.1: what it holds keeps its
 * line); a line the reader cannot see is said to be not available.
 */
export function LineName({
  line,
  variant = 'inline',
}: {
  line: Schemas['BusinessLine'] | undefined;
  variant?: LineBadgeVariant;
}) {
  const { t } = useTranslation('common');
  if (line === undefined) return <>{t('records.unknownRecord')}</>;
  return (
    <>
      <LineBadge colour={line.colour} variant={variant}>
        {line.name}
      </LineBadge>
      {line.archivedAt === undefined ? null : (
        <>
          {' '}
          <Badge tone="warning">{t('records.archived')}</Badge>
        </>
      )}
    </>
  );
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
