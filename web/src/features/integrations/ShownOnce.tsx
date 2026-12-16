// What a new capture token and a new ingest key share (docs/SPEC.md R-5.1.19): the dialog that shows the
// secret this once, and the confirmation that revokes one for good.
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { Button, Icon } from '../../ui/base';
import { ErrorMessage, type Messages } from '../../ui/messages';
import { Confirm, Dialog, DialogClose, useToast } from '../../ui/overlay';
import styles from './Integrations.module.css';

/**
 * A new secret, this once (docs/assumptions/inbound.md#a82): the warning that it is shown only now, then
 * what to take away. Closed, it is gone from the page, so a stray press outside leaves it open; Esc, the
 * close button and "Done" close it (assumed, inbound.md#a87). `replayed`: the answer held no secret.
 */
export function ShownOnce({
  title,
  description,
  replayed,
  warning,
  onClose,
  children,
}: {
  title: string;
  description: string;
  /** What to say instead of the secret when the answer held none (a replay); undefined: it held one. */
  replayed: string | undefined;
  warning: string;
  onClose: () => void;
  children: ReactNode;
}) {
  const { t } = useTranslation('integrations');
  return (
    <Dialog
      open
      size="lg"
      keepOnPressOutside
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={title}
      description={replayed ?? description}
      footer={
        <DialogClose>
          <Button variant="primary">{t('shown.done')}</Button>
        </DialogClose>
      }
    >
      {replayed === undefined ? (
        <div className={styles['shown']}>
          <p className={styles['warning']}>
            <Icon.CircleAlert size={16} />
            <span>{warning}</span>
          </p>
          {children}
        </div>
      ) : null}
    </Dialog>
  );
}

/** Revokes a secret after asking, for good; a refusal is said in the confirmation, which stays open. */
export function RevokeConfirm({
  open,
  onOpenChange,
  title,
  text,
  confirmLabel,
  done,
  revoke,
  error,
  errors,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  text: string;
  confirmLabel: string;
  /** The toast once it is revoked. */
  done: string;
  revoke: () => Promise<unknown>;
  error: unknown;
  errors: Messages;
}) {
  const toast = useToast();
  return (
    <Confirm
      open={open}
      onOpenChange={onOpenChange}
      title={title}
      description={text}
      confirmLabel={confirmLabel}
      onConfirm={() =>
        revoke().then(() => {
          toast.success(done);
        })
      }
    >
      {error === null || error === undefined ? null : <ErrorMessage error={error} messages={errors} />}
    </Confirm>
  );
}
