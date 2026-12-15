import * as DialogPrimitive from '@radix-ui/react-dialog';
import { useRef, type ReactElement, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { IconButton } from '../base';
import { cx } from '../base/cx';
import { CloseGlyph } from './CloseGlyph';
import styles from './Dialog.module.css';
import type { OpenStateProps } from './useOpenState';

export type DialogSize = 'sm' | 'md' | 'lg';
export type DrawerSide = 'right' | 'left';

interface PanelProps extends OpenStateProps {
  /** Opens the dialog: a Button or IconButton, given its own label. Leave out when `open` is held. */
  trigger?: ReactElement | undefined;
  /** Names the dialog (aria-labelledby): required. */
  title: ReactNode;
  /** A sentence under the title, read with it (aria-describedby). */
  description?: ReactNode;
  children?: ReactNode;
  /** The actions, at the end: e.g. a DialogClose around "Cancel" and the primary action. */
  footer?: ReactNode;
}

export type DialogProps = PanelProps & {
  /** Width: sm 24 rem, md 32 rem (default), lg 44 rem; never wider than the screen. */
  size?: DialogSize;
};

export type DrawerProps = PanelProps & {
  /** The edge it slides from: right (default) or left. Full screen at phone width either way. */
  side?: DrawerSide;
};

type SheetProps = PanelProps & { className: string | undefined; kind: 'dialog' | 'drawer' };

/**
 * A modal panel (Radix Dialog): the focus moves in, stays in (Tab wraps) and returns to what opened it;
 * Esc, the close button and a click outside close it (without a trigger, the focus returns to what had
 * it when the dialog opened); the page behind is inert and does not scroll.
 */
function Sheet({
  open,
  defaultOpen,
  onOpenChange,
  trigger,
  title,
  description,
  children,
  footer,
  className,
  kind,
}: SheetProps) {
  const { t } = useTranslation('common');
  // Radix gives the focus back only to its own trigger. A dialog opened some other way (held `open`, from
  // a menu or the command palette) gives it back to what had it when it opened, if that is still there.
  const opener = useRef<HTMLElement | null>(null);
  return (
    <DialogPrimitive.Root
      {...(open !== undefined && { open })}
      {...(defaultOpen !== undefined && { defaultOpen })}
      {...(onOpenChange && { onOpenChange })}
    >
      {trigger ? <DialogPrimitive.Trigger asChild>{trigger}</DialogPrimitive.Trigger> : null}
      <DialogPrimitive.Portal>
        <DialogPrimitive.Overlay className={styles['scrim']} />
        <DialogPrimitive.Content
          className={cx(styles['panel'], styles[kind], className)}
          // Modal (WAI-ARIA dialog pattern); Radix also hides the rest of the page from screen readers.
          aria-modal="true"
          onOpenAutoFocus={() => {
            opener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
          }}
          onCloseAutoFocus={(event) => {
            const back = opener.current;
            opener.current = null;
            if (!trigger && back?.isConnected) {
              event.preventDefault();
              back.focus();
            }
          }}
          // Without a description nothing describes the dialog (Radix's documented opt-out).
          {...(description === undefined && { 'aria-describedby': undefined })}
        >
          <div className={styles['header']}>
            <DialogPrimitive.Title className={styles['title']}>{title}</DialogPrimitive.Title>
            <DialogPrimitive.Close asChild>
              <IconButton size="sm" label={t('ui.close')} icon={<CloseGlyph />} />
            </DialogPrimitive.Close>
          </div>
          {description === undefined ? null : (
            <DialogPrimitive.Description className={styles['description']}>
              {description}
            </DialogPrimitive.Description>
          )}
          <div className={styles['body']}>{children}</div>
          {footer ? <div className={styles['footer']}>{footer}</div> : null}
        </DialogPrimitive.Content>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  );
}

/** A modal dialog in the middle of the screen, for a short task (a form, a choice). */
export function Dialog({ size = 'md', ...props }: DialogProps) {
  return <Sheet {...props} kind="dialog" className={styles[size]} />;
}

/** A modal dialog sliding in from an edge, for a longer task beside the page (editing a record). */
export function Drawer({ side = 'right', ...props }: DrawerProps) {
  return <Sheet {...props} kind="drawer" className={styles[side]} />;
}

/** Closes the dialog or drawer it sits in when its child (a Button) is pressed: "Cancel", "Done". */
export function DialogClose({ children }: { children: ReactElement }) {
  return <DialogPrimitive.Close asChild>{children}</DialogPrimitive.Close>;
}
