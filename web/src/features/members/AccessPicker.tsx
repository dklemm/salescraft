import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { Schemas } from '../../api/client';
import { Checkbox, RadioGroup } from '../../ui/base';
import styles from './Members.module.css';

type Access = Schemas['Access'];

/**
 * A member's business-line access: all lines (including lines created later) or a chosen set
 * (docs/SPEC.md §2). The server checks what is chosen; this only offers the lines there are. lines may
 * hold archived lines: one the access held when the picker opened is shown, marked archived, so it can
 * be unticked, but an archived line is never offered to grant (assumed 2026-12-14, not confirmed;
 * docs/assumptions/crm-core.md, review finding web#1).
 */
export function AccessPicker({
  value,
  onChange,
  lines,
}: {
  value: Access;
  onChange: (access: Access) => void;
  lines: readonly Schemas['BusinessLine'][];
}) {
  const { t } = useTranslation('members');
  const id = useId();
  // The access as the picker opened: an archived line stays listed after it is unticked.
  const [held] = useState(() => new Set(value.businessLines));
  const shown = lines.filter((l) => l.archivedAt === undefined || held.has(l.id));
  const toggle = (lineId: string, on: boolean) => {
    const chosen = value.businessLines.filter((l) => l !== lineId);
    onChange({ allLines: false, businessLines: on ? [...chosen, lineId] : chosen });
  };
  const hintId = `${id}-hint`;
  return (
    <div className={styles['access']}>
      <RadioGroup
        label={t('access.legend')}
        value={value.allLines ? 'all' : 'chosen'}
        onValueChange={(next) => {
          onChange(
            next === 'all'
              ? { allLines: true, businessLines: [] }
              : { allLines: false, businessLines: value.businessLines },
          );
        }}
        options={[
          { value: 'all', label: t('access.all') },
          { value: 'chosen', label: t('access.chosen'), disabled: shown.length === 0 },
        ]}
        {...(shown.length === 0 && { 'aria-describedby': hintId })}
      />
      {shown.length === 0 ? (
        <p className={styles['hint']} id={hintId}>
          {t('access.noLines')}
        </p>
      ) : null}
      {!value.allLines ? (
        <div role="group" aria-label={t('access.chosen')} className={styles['lines']}>
          {shown.map((l) => (
            <Checkbox
              key={l.id}
              label={l.archivedAt === undefined ? l.name : t('access.archivedLine', { name: l.name })}
              checked={value.businessLines.includes(l.id)}
              onCheckedChange={(next) => {
                toggle(l.id, next === true);
              }}
            />
          ))}
        </div>
      ) : null}
    </div>
  );
}
