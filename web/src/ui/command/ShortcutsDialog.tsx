import { useTranslation } from 'react-i18next';

import { Dialog } from '../overlay';
import styles from './Command.module.css';
import type { Shortcut } from './shortcuts';
import { ShortcutKeys } from './ShortcutKeys';

export interface ShortcutRow {
  label: string;
  keys: Shortcut;
}

export interface ShortcutSection {
  heading: string;
  rows: readonly ShortcutRow[];
}

export interface ShortcutsDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  sections: readonly ShortcutSection[];
  apple: boolean;
}

/** The `?` overview: every shortcut on the page, under the heading of its commands. */
export function ShortcutsDialog({ open, onOpenChange, sections, apple }: ShortcutsDialogProps) {
  const { t } = useTranslation('common');
  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('ui.command.shortcuts')}
      description={t('ui.command.shortcutsHint')}
    >
      {sections.map((section) => (
        <section key={section.heading} className={styles['section']}>
          <h3 className={styles['sectionHeading']}>{section.heading}</h3>
          <dl className={styles['rows']}>
            {section.rows.map((row) => (
              <div key={row.label} className={styles['row']}>
                <dt>{row.label}</dt>
                <dd>
                  <ShortcutKeys keys={row.keys} apple={apple} />
                </dd>
              </div>
            ))}
          </dl>
        </section>
      ))}
    </Dialog>
  );
}
