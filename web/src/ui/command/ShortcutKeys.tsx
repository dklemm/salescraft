import { Fragment } from 'react';
import { useTranslation } from 'react-i18next';

import { Kbd } from '../base';
import styles from './Command.module.css';
import { keycap, type Shortcut } from './shortcuts';

/** The palette's chord in a Shortcut: the platform's modifier with K (⌘K, Ctrl+K). */
export const PALETTE_CHORD = 'Mod+k';

/**
 * A shortcut as keycaps: `G then M`, `?`, `⌘ K`. `Mod+` stands for ⌘ on Apple platforms and Ctrl
 * elsewhere, in every language (docs/proposals/design-system.md §3.7: ⌘K / Ctrl+K is universal).
 */
export function ShortcutKeys({ keys, apple }: { keys: Shortcut; apple: boolean }) {
  const { t } = useTranslation('common');
  return (
    <span className={styles['keys']}>
      {keys.map((key, i) => (
        <Fragment key={i}>
          {i > 0 ? <span className={styles['then']}>{t('ui.command.then')}</span> : null}
          {key.startsWith('Mod+') ? (
            <>
              <Kbd>{apple ? '⌘' : 'Ctrl'}</Kbd>
              <Kbd>{keycap(key.slice(4))}</Kbd>
            </>
          ) : (
            <Kbd>{keycap(key)}</Kbd>
          )}
        </Fragment>
      ))}
    </span>
  );
}
