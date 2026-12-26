import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { Schemas } from '../../api/client';
import { Checkbox, RadioGroup } from '../../ui/base';
import styles from './Members.module.css';

type Access = Schemas['Access'];

/**
 * A member's business-line access: all lines (including lines created later) or a chosen set, none
 * included (docs/SPEC.md §2; a member may have no lines, docs/decisions/2026-12-22-sign-in-is-per-
 * workspace-either-passwords-or-one-oidc-provid.md). The server checks what is chosen; this only offers
 * the lines there are. lines may
 * hold archived lines: one the access held when the picker opened is shown, marked archived, so it can
 * be unticked, but an archived line is never offered to grant (assumed 2026-12-14, not confirmed;
 * docs/assumptions/crm-core.md, review finding web#1).
 */
export function AccessPicker({
  value,
  onChange,
  lines,
  label,
  hint,
}: {
  value: Access;
  onChange: (access: Access) => void;
  lines: readonly Schemas['BusinessLine'][];
  /** The group's name; "Business lines" unless given (Settings › Sign-in names the newcomers'). */
  label?: string;
  /** A line under the name that says whose lines these are. */
  hint?: string;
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
  const ownHintId = `${id}-own`;
  const describedBy = [hint === undefined ? null : ownHintId, shown.length === 0 ? hintId : null].filter(
    (d) => d !== null,
  );
  return (
    <div className={styles['access']}>
      <RadioGroup
        label={label ?? t('access.legend')}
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
          { value: 'chosen', label: t('access.chosen') },
        ]}
        {...(describedBy.length > 0 && { 'aria-describedby': describedBy.join(' ') })}
      />
      {hint === undefined ? null : (
        <p className={styles['hint']} id={ownHintId}>
          {hint}
        </p>
      )}
      {shown.length === 0 ? (
        <p className={styles['hint']} id={hintId}>
          {t('access.noLines')}
        </p>
      ) : null}
      {!value.allLines && shown.length > 0 ? (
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
