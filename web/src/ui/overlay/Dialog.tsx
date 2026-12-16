import * as DialogPrimitive from '@radix-ui/react-dialog';
import { useId, type ReactElement, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { IconButton } from '../base';
import { cx } from '../base/cx';
import { CloseGlyph } from './CloseGlyph';
import styles from './Dialog.module.css';
import type { OpenStateProps } from './useOpenState';
import { useReturnFocus } from './useReturnFocus';
import { useScrolls } from './useScrolls';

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
  /**
   * A press outside leaves it open: for a dialog whose content is lost when it closes (a secret shown
   * once). Esc, the close button and its own actions still close it.
   */
  keepOnPressOutside?: boolean;
};

export type DrawerProps = PanelProps & {
  /** The edge it slides from: right (default) or left. Full screen at phone width either way. */
  side?: DrawerSide;
};

type SheetProps = PanelProps & {
  className: string | undefined;
  kind: 'dialog' | 'drawer';
  keepOnPressOutside?: boolean | undefined;
};

/**
 * A modal panel (Radix Dialog): the focus moves in, stays in (Tab wraps) and returns to what opened it;
 * Esc, the close button and a click outside close it (without a trigger, the focus returns to what had
 * it when the dialog opened), unless `keepOnPressOutside`; the page behind is inert and does not scroll.
 * A body taller than its room scrolls and is then a Tab stop of its own, after the close button and
 * named by the title, so the keyboard can scroll it even when it holds only text (WCAG 2.1.1).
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
  keepOnPressOutside = false,
}: SheetProps) {
  const { t } = useTranslation('common');
  const returnFocus = useReturnFocus(trigger);
  const titleId = useId();
  const [bodyRef, bodyScrolls] = useScrolls();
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
          {...returnFocus}
          {...(keepOnPressOutside && {
            onInteractOutside: (e: Event) => {
              e.preventDefault();
            },
          })}
          // Without a description nothing describes the dialog (Radix's documented opt-out).
          {...(description === undefined && { 'aria-describedby': undefined })}
        >
          <div className={styles['header']}>
            <DialogPrimitive.Title id={titleId} className={styles['title']}>
              {title}
            </DialogPrimitive.Title>
            <DialogPrimitive.Close asChild>
              <IconButton size="sm" label={t('ui.close')} icon={<CloseGlyph />} />
            </DialogPrimitive.Close>
          </div>
          {description === undefined ? null : (
            <DialogPrimitive.Description className={styles['description']}>
              {description}
            </DialogPrimitive.Description>
          )}
          <div
            ref={bodyRef}
            className={styles['body']}
            {...(bodyScrolls && {
              tabIndex: 0,
              role: 'region',
              'aria-labelledby': titleId,
            })}
          >
            {children}
          </div>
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
