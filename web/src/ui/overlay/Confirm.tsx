import * as AlertDialog from '@radix-ui/react-alert-dialog';
import { useRef, useState, type ReactElement, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { Button } from '../base';
import { cx } from '../base/cx';
import styles from './Dialog.module.css';
import { useOpenState, type OpenStateProps } from './useOpenState';

export type ConfirmProps = OpenStateProps & {
  /**
   * Opens the confirmation: the Button that asks for the action. Leave out when `open` is held; the
   * focus then returns on close to where it was when the confirmation opened.
   */
  trigger?: ReactElement | undefined;
  /** The question, naming what happens: "Revoke the invitation to ana@example.com?" */
  title: ReactNode;
  /** What follows from it, in a sentence ("They can no longer use the link."). */
  description?: ReactNode;
  /** More content under the description: an error beside the action that failed, for one. */
  children?: ReactNode;
  /** The action, named on its button ("Revoke invitation"), never "OK" or "Yes". */
  confirmLabel: string;
  /** The way out; "Cancel" by default. */
  cancelLabel?: string;
  /** danger (default) for an action that destroys or takes away; primary for any other. */
  tone?: 'danger' | 'primary';
  /**
   * Runs the action. A promise keeps the confirmation open, its button busy, until it settles:
   * fulfilled closes it; rejected leaves it open for the caller to show the error (as `children`) and
   * the person to try again or cancel.
   */
  onConfirm: (() => void) | (() => Promise<unknown>);
};

/**
 * Asks before an action that cannot simply be undone (Radix AlertDialog): the focus starts on Cancel,
 * a click outside does not close it, Esc and Cancel do.
 */
export function Confirm({
  trigger,
  title,
  description,
  children,
  confirmLabel,
  cancelLabel,
  tone = 'danger',
  onConfirm,
  ...state
}: ConfirmProps) {
  const { t } = useTranslation('common');
  const [open, setOpen] = useOpenState(state);
  const [busy, setBusy] = useState(false);
  // Without a trigger (opened by its owner, from a menu item for one), the focus goes back on close to
  // where it was when the confirmation opened; Radix would return it only to its own trigger.
  const returnFocus = useRef<HTMLElement | null>(null);

  const confirm = () => {
    const result = onConfirm();
    if (!(result instanceof Promise)) {
      setOpen(false);
      return;
    }
    setBusy(true);
    result.then(
      () => {
        setBusy(false);
        setOpen(false);
      },
      () => {
        // The caller shows its own error (its mutation's state); the confirmation stays to retry.
        setBusy(false);
      },
    );
  };

  return (
    <AlertDialog.Root
      open={open}
      onOpenChange={(next) => {
        // While the action runs, it cannot be cancelled from here: it is already on its way.
        if (!busy) setOpen(next);
      }}
    >
      {trigger ? <AlertDialog.Trigger asChild>{trigger}</AlertDialog.Trigger> : null}
      <AlertDialog.Portal>
        <AlertDialog.Overlay className={styles['scrim']} />
        <AlertDialog.Content
          className={cx(styles['panel'], styles['dialog'], styles['sm'])}
          // Modal (WAI-ARIA dialog pattern); Radix also hides the rest of the page from screen readers.
          aria-modal="true"
          {...(description === undefined && { 'aria-describedby': undefined })}
          {...(!trigger && {
            onOpenAutoFocus: () => {
              returnFocus.current =
                document.activeElement instanceof HTMLElement ? document.activeElement : null;
            },
            onCloseAutoFocus: (event: Event) => {
              event.preventDefault();
              const target = returnFocus.current;
              returnFocus.current = null;
              if (target?.isConnected) target.focus();
            },
          })}
        >
          <div className={styles['header']}>
            <AlertDialog.Title className={styles['title']}>{title}</AlertDialog.Title>
          </div>
          {description === undefined ? null : (
            <AlertDialog.Description className={styles['description']}>{description}</AlertDialog.Description>
          )}
          <div className={styles['body']}>{children}</div>
          <div className={styles['footer']}>
            <AlertDialog.Cancel asChild>
              <Button disabled={busy}>{cancelLabel ?? t('cancel')}</Button>
            </AlertDialog.Cancel>
            <Button variant={tone} loading={busy} onClick={confirm}>
              {confirmLabel}
            </Button>
          </div>
        </AlertDialog.Content>
      </AlertDialog.Portal>
    </AlertDialog.Root>
  );
}
