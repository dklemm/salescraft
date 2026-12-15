import * as ToastPrimitive from '@radix-ui/react-toast';
import { createContext, useCallback, useContext, useMemo, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { IconButton } from '../base';
import { cx } from '../base/cx';
import { CloseGlyph } from './CloseGlyph';
import styles from './Toast.module.css';

/**
 * success: something the person did went through ("Invitation sent"); info: anything else worth a
 * note. There is no error toast: an error is shown inline, beside what failed, until it is dealt with.
 */
export type ToastTone = 'success' | 'info';

export interface ToastOptions {
  /** A second line, when the title alone does not say enough. */
  description?: string;
}

export interface Toaster {
  success: (title: string, options?: ToastOptions) => void;
  info: (title: string, options?: ToastOptions) => void;
}

interface Item {
  id: number;
  tone: ToastTone;
  title: string;
  description: string | undefined;
}

/** How long a toast stays, unless pointed at or focused (which pauses it). */
export const TOAST_DURATION_MS = 5000;

/** At most this many at once; a newer one pushes the oldest out. */
export const MAX_TOASTS = 3;

const ToastContext = createContext<Toaster | null>(null);

/**
 * Holds the toasts of the app and shows them in a corner (Radix Toast): announced politely to screen
 * readers, gone after five seconds unless pointed at or focused, closed by a swipe, Esc or their
 * close button, reachable with F8. Mounted once, around the app (the shell).
 */
export function ToastProvider({ children }: { children: ReactNode }) {
  const { t } = useTranslation('common');
  const [items, setItems] = useState<Item[]>([]);
  const nextId = useRef(0);

  const show = useCallback((tone: ToastTone, title: string, options?: ToastOptions) => {
    nextId.current += 1;
    const item = { id: nextId.current, tone, title, description: options?.description };
    setItems((current) => [...current, item].slice(-MAX_TOASTS));
  }, []);

  const toaster = useMemo<Toaster>(
    () => ({
      success: (title, options) => {
        show('success', title, options);
      },
      info: (title, options) => {
        show('info', title, options);
      },
    }),
    [show],
  );

  const remove = (id: number) => {
    setItems((current) => current.filter((item) => item.id !== id));
  };

  return (
    <ToastContext.Provider value={toaster}>
      <ToastPrimitive.Provider
        label={t('ui.notification')}
        duration={TOAST_DURATION_MS}
        swipeDirection="right"
      >
        {children}
        {items.map((item) => (
          <ToastPrimitive.Root
            key={item.id}
            // background: announced politely (aria-live="polite"), never interrupting.
            type="background"
            className={cx(styles['toast'], styles[item.tone])}
            onOpenChange={(open) => {
              if (!open) remove(item.id);
            }}
          >
            <div className={styles['text']}>
              <ToastPrimitive.Title className={styles['title']}>{item.title}</ToastPrimitive.Title>
              {item.description === undefined ? null : (
                <ToastPrimitive.Description className={styles['description']}>
                  {item.description}
                </ToastPrimitive.Description>
              )}
            </div>
            <ToastPrimitive.Close asChild>
              <IconButton size="sm" label={t('ui.dismissNotification')} icon={<CloseGlyph size={14} />} />
            </ToastPrimitive.Close>
          </ToastPrimitive.Root>
        ))}
        <ToastPrimitive.Viewport
          className={styles['viewport']}
          label={t('ui.notifications', { hotkey: 'F8' })}
        />
      </ToastPrimitive.Provider>
    </ToastContext.Provider>
  );
}

/** Shows a toast: `useToast().success(t('members:toast.invited'))`. Needs a ToastProvider around. */
export function useToast(): Toaster {
  const toaster = useContext(ToastContext);
  if (toaster === null) throw new Error('useToast needs a ToastProvider around the component');
  return toaster;
}
